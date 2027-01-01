package voice

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// InputType is one of StreamType.
type InputType string

// StreamType is the format of what a resource is made from. Usually it is recognized by itself, Arbitrary always uses ffmpeg.
// Only Raw has to be named: sound without any header, 48,000 times per second two numbers (left and right) of 16 bits.
var StreamType = struct{ Arbitrary, OggOpus, WebmOpus, Opus, Raw InputType }{"arbitrary", "ogg/opus", "webm/opus", "opus", "raw"}

// CreateAudioResourceOptions are all optional.
type CreateAudioResourceOptions struct {
	InputType InputType
	Metadata  any // kept in AudioResource.Metadata
	// SilencePaddingFrames is how many packets of silence follow at the end, 5 without it.
	SilencePaddingFrames *int
	// Bitrate is how many bits per second the sound gets, 128,000 without it. It only counts where the sound has to be converted.
	Bitrate int
}

// FFmpegPath is the program that converts everything that is not Opus yet, such as MP3.
var FFmpegPath = "ffmpeg"

// ErrNoFFmpeg: the format needs ffmpeg, but it is not installed.
var ErrNoFFmpeg = errors.New("voice: ffmpeg is not installed, only Opus in Ogg or WebM works without it")

var (
	errNothing = errors.New("voice: nothing to play yet")
	errEnd     = errors.New("voice: the end")
)

const (
	defaultBitrate = 128000
	readAhead      = 50 // packets, one second
)

// AudioResource is something to play, such as a song. See CreateAudioResource.
type AudioResource struct {
	// Metadata is whatever should be known about it, such as the title.
	Metadata any
	// Volume changes how loud it is, also while it is playing.
	Volume *VolumeTransformer

	open    func(ctx context.Context) (sounds, error)
	feed    *feed // nil if it is no io.Reader
	padding int
	ctx     context.Context //nolint:containedctx // ends with the resource
	stop    context.CancelFunc
	sounds  chan sound

	mu     sync.Mutex
	player *AudioPlayer
	over   bool // the end is in sounds, or nobody needs it any more
	err    error

	// Only the player uses the rest.
	fading int // packets of silence that are left, -1 before the end
	played atomic.Int64
	coder  *coder
	recent [][]byte // the last packets, a decoder needs them to begin in the middle
	ready  [][]byte // converted, but not played yet
}

// sound is a piece of what is played, either as an Opus packet or as numbers.
type sound struct {
	opus []byte
	raw  []float32
}

// sounds gives one piece after the other, io.EOF at the end.
type sounds interface {
	next() (sound, error)
	close()
}

// CreateAudioResource prepares a path, an address on the web, an io.Reader (closed at the end if possible) or a Source to play.
// All but Opus in Ogg or WebM needs ffmpeg. Never pass on paths or addresses people have typed: ffmpeg opens whatever they name.
func CreateAudioResource(input any, options ...CreateAudioResourceOptions) (*AudioResource, error) {
	o := first(options)
	r := &AudioResource{
		Metadata: o.Metadata, Volume: &VolumeTransformer{}, padding: silenceFrames, fading: -1, sounds: make(chan sound, readAhead),
	}
	r.Volume.SetVolume(1)
	if o.SilencePaddingFrames != nil {
		r.padding = max(*o.SilencePaddingFrames, 0)
	}
	if o.Bitrate <= 0 {
		o.Bitrate = defaultBitrate
	}
	r.coder = &coder{bitrate: o.Bitrate}
	r.ctx, r.stop = context.WithCancel(context.Background())
	convert := func(ctx context.Context, from string, in io.Reader) (sounds, error) {
		return convert(ctx, from, in, o.Bitrate, r.Volume.Volume() != 1)
	}
	switch in := input.(type) {
	case string:
		kind := o.InputType
		if strings.Contains(in, "://") {
			kind = StreamType.Arbitrary
		} else {
			f, err := os.Open(in)
			if err != nil {
				return nil, fmt.Errorf("voice: %w", err)
			}
			if kind == "" {
				kind = sniff(bufio.NewReaderSize(f, sniffSize))
			}
			_ = f.Close()
		}
		if kind == StreamType.Arbitrary {
			if err := needsFFmpeg(); err != nil {
				return nil, err
			}
			r.open = func(ctx context.Context) (sounds, error) { return convert(ctx, in, nil) }
			break
		}
		r.open = func(context.Context) (sounds, error) {
			f, err := os.Open(in)
			if err != nil {
				return nil, err
			}
			return read(kind, bufio.NewReader(f), f)
		}
	case Source:
		r.open = func(context.Context) (sounds, error) { return &packets{Source: in, closer: closerOf(in)}, nil }
	case io.Reader:
		if o.InputType == StreamType.Opus {
			return nil, errors.New("voice: plain Opus packets have no borders in an io.Reader, use something with NextFrame")
		}
		if o.InputType == StreamType.Arbitrary {
			if err := needsFFmpeg(); err != nil {
				return nil, err
			}
		}
		r.feed = &feed{Reader: in}
		r.open = func(ctx context.Context) (sounds, error) {
			b, kind := bufio.NewReaderSize(r.feed, sniffSize), o.InputType
			if kind == "" {
				kind = sniff(b)
			}
			if kind != StreamType.Arbitrary {
				return read(kind, b, nil)
			}
			if err := needsFFmpeg(); err != nil {
				return nil, err
			}
			return convert(ctx, "pipe:0", b)
		}
	default:
		return nil, fmt.Errorf("voice: an audio resource needs a path, an address, an io.Reader or a voice.Source, not %T", input)
	}
	return r, nil
}

func needsFFmpeg() error {
	if _, err := exec.LookPath(FFmpegPath); err != nil {
		return ErrNoFFmpeg
	}
	return nil
}

func closerOf(v any) io.Closer {
	c, _ := v.(io.Closer)
	return c
}

// PlaybackDuration is how much of it has been played.
func (r *AudioResource) PlaybackDuration() time.Duration { return time.Duration(r.played.Load()) }

// AudioPlayer is the player that has it, nil before Play and after the end.
func (r *AudioResource) AudioPlayer() *AudioPlayer {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.player
}

// Ended reports whether it is over. It cannot be played again then.
func (r *AudioResource) Ended() bool { return r.ctx.Err() != nil }

// take gives it to a player, once.
func (r *AudioResource) take(p *AudioPlayer) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.player != nil || r.ctx.Err() != nil {
		return false
	}
	r.player = p
	return true
}

func (r *AudioResource) close() {
	r.stop()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.player = nil
}

// load reads ahead, so that a slow disk or network is not heard.
func (r *AudioResource) load() {
	if r.feed != nil {
		defer context.AfterFunc(r.ctx, r.feed.close)() // open may be waiting for the first sound
		defer r.feed.close()
	}
	s, err := r.open(r.ctx)
	if err == nil {
		defer context.AfterFunc(r.ctx, s.close)() // also ends a read that is waiting
		defer s.close()
	}
	for n := 0; err == nil; n++ {
		var x sound
		if x, err = s.next(); err != nil {
			break
		}
		select {
		case r.sounds <- x:
		case <-r.ctx.Done():
			return
		}
		if n == 0 {
			r.tell()
		}
	}
	if r.feed != nil && errors.Is(err, io.EOF) {
		err = r.feed.reason()
	}
	r.mu.Lock()
	if r.over = true; !errors.Is(err, io.EOF) && r.ctx.Err() == nil {
		r.err = err
	}
	r.mu.Unlock()
	close(r.sounds)
	r.tell()
}

func (r *AudioResource) tell() {
	if p := r.AudioPlayer(); p != nil {
		p.nudge()
	}
}

// loaded reports whether there is a first sound or already the end.
func (r *AudioResource) loaded() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.over || len(r.sounds) > 0
}

// failure is why it ended too early.
func (r *AudioResource) failure() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}

// fade begins the end. It reports whether there is some silence left to play.
func (r *AudioResource) fade() bool {
	if r.fading < 0 {
		r.fading = r.padding
	}
	return r.fading > 0
}

// read returns the next packet, errNothing if there is none for the moment and errEnd after the last one.
func (r *AudioResource) read() ([]byte, time.Duration, error) {
	if r.fading < 0 {
		packet, err := r.packet()
		if err == nil {
			d := frameDuration(packet)
			r.played.Add(int64(d))
			return packet, d, nil
		}
		if errors.Is(err, errNothing) {
			return nil, 0, err
		}
		r.fade()
	}
	if r.fading == 0 {
		return nil, 0, errEnd
	}
	r.fading--
	return SilenceFrame, frameTime, nil
}

func (r *AudioResource) packet() ([]byte, error) {
	for len(r.ready) == 0 {
		var s sound
		select {
		case x, more := <-r.sounds:
			if !more {
				if r.ready = r.coder.rest(); len(r.ready) == 0 {
					return nil, errEnd
				}
				continue
			}
			s = x
		default:
			return nil, errNothing
		}
		volume := r.Volume.Volume()
		if s.opus != nil && volume == 1 && !r.coder.used {
			if r.recent = append(r.recent, s.opus); len(r.recent) > 4 {
				r.recent = r.recent[1:]
			}
			return s.opus, nil
		}
		if err := r.coder.begin(r.recent); err != nil {
			return nil, r.broken(err)
		}
		r.recent = nil
		var err error
		if r.ready, err = r.coder.put(s, volume); err != nil {
			return nil, r.broken(err)
		}
	}
	p := r.ready[0]
	r.ready = r.ready[1:]
	return p, nil
}

func (r *AudioResource) broken(err error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.err = err
	return errEnd
}

// VolumeTransformer is AudioResource.Volume.
type VolumeTransformer struct{ bits atomic.Uint64 }

// How loud something seems does not grow as fast as the numbers: ten decibels more sound twice as loud.
const loudness = 1.6609640474436813 // log2(10)/2

// Volume is how loud the resource is. 1 leaves it as it is.
func (v *VolumeTransformer) Volume() float64 { return math.Float64frombits(v.bits.Load()) }

// SetVolume changes how loud the resource is: 0.5 is half and 2 is double, 0 is silent.
func (v *VolumeTransformer) SetVolume(volume float64) {
	if math.IsNaN(volume) || volume < 0 {
		volume = 0
	}
	v.bits.Store(math.Float64bits(volume))
}

// VolumeLogarithmic is the volume as people hear it: at 0.5 it seems half as loud.
func (v *VolumeTransformer) VolumeLogarithmic() float64 { return math.Pow(v.Volume(), 1/loudness) }

// SetVolumeLogarithmic changes the volume the way people hear it, which suits a slider best.
func (v *VolumeTransformer) SetVolumeLogarithmic(volume float64) {
	v.SetVolume(math.Pow(max(volume, 0), loudness))
}

// VolumeDecibels is the volume in decibels, 0 leaves the resource as it is.
func (v *VolumeTransformer) VolumeDecibels() float64 { return 20 * math.Log10(v.Volume()) }

// SetVolumeDecibels changes the volume in decibels: -6 is about half, 6 about double.
func (v *VolumeTransformer) SetVolumeDecibels(db float64) { v.SetVolume(math.Pow(10, db/20)) }
