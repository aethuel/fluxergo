package voice

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/livekit/server-sdk-go/v2/e2ee/types"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"

	fluxer "github.com/aethuel/fluxergo"
)

// Codec is a video format.
type Codec string

// Supported video formats. Every client can play H.264 and VP8, the others
// depend on browser and device.
const (
	H264 Codec = webrtc.MimeTypeH264
	VP8  Codec = webrtc.MimeTypeVP8
	VP9  Codec = webrtc.MimeTypeVP9
	AV1  Codec = webrtc.MimeTypeAV1
	H265 Codec = webrtc.MimeTypeH265
)

// ErrNotVideo: the file has no format fluxergo can send.
var ErrNotVideo = errors.New("voice: unsupported video (want .h264, .h265 or .ivf with VP8, VP9, AV1)")

// VideoSource provides encoded pictures, io.EOF at the end.
type VideoSource interface {
	Codec() Codec
	// NextPicture returns a picture and how long it is shown. It is only valid
	// until the next call.
	NextPicture() ([]byte, time.Duration, error)
}

// VideoOptions describes a stream.
type VideoOptions struct {
	Screen        bool // as a screen share instead of a camera
	Width, Height int  // picture size, so that others know the area in advance

	// Audio is the sound for the video as an Ogg Opus stream (optional). Both start together.
	Audio io.Reader
}

// PlayVideoFile sends .ivf (VP8, VP9, AV1), .h264 or .h265. fps only applies to the last
// two. See wiki/Voice-and-Video.md for matching ffmpeg commands.
func (c *Connection) PlayVideoFile(ctx context.Context, path string, fps float64, opts VideoOptions) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	var src VideoSource
	switch {
	case strings.HasSuffix(path, ".ivf"):
		src, err = NewIVFSource(f)
	case strings.HasSuffix(path, ".h264"), strings.HasSuffix(path, ".264"):
		src = NewH264Source(f, fps)
	case strings.HasSuffix(path, ".h265"), strings.HasSuffix(path, ".hevc"):
		src = NewH265Source(f, fps)
	default:
		err = ErrNotVideo
	}
	if err != nil {
		return err
	}
	return c.PlayVideo(ctx, src, opts)
}

// PlayVideo sends pictures in time until src or ctx ends or the connection closes.
// Camera and screen work at the same time, but only one stream of each kind.
func (c *Connection) PlayVideo(ctx context.Context, src VideoSource, opts VideoOptions) error {
	lock := &c.camera
	if opts.Screen {
		lock = &c.screen
	}
	lock.Lock()
	defer lock.Unlock()

	if err := c.setVideo(ctx, opts.Screen, true); err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = c.setVideo(ctx, opts.Screen, false)
	}()

	out := &output{c: c, name: "fluxergo-video", mime: string(src.Codec()), source: livekit.TrackSource_CAMERA, opts: opts, wanted: make(chan struct{}, 1)}
	if opts.Screen {
		out.source = livekit.TrackSource_SCREEN_SHARE
	}
	defer out.close()
	if _, err := out.track(ctx); err != nil {
		return err
	}

	var sound *output
	var audio Source
	if opts.Audio != nil {
		var err error
		if audio, err = NewOggSource(opts.Audio); err != nil {
			return err
		}
		sound = &output{c: c, name: "fluxergo-audio", mime: webrtc.MimeTypeOpus, source: livekit.TrackSource_MICROPHONE}
		if opts.Screen {
			sound.source = livekit.TrackSource_SCREEN_SHARE_AUDIO
		}
		defer sound.close()
		if _, err := sound.track(ctx); err != nil {
			return err
		}
	}
	next, err := c.leadIn(ctx, out, sound, src)
	if err != nil {
		return err
	}
	if sound != nil {
		ctx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = c.pace(ctx, sound, func() ([]byte, time.Duration, error) {
				p, err := audio.NextFrame()
				return p, frameDuration(p), err
			})
		}()
		defer func() { stop(); <-done }()
	}
	return c.pace(ctx, out, next)
}

func (c *Connection) setVideo(ctx context.Context, screen, on bool) error {
	c.mu.Lock()
	if screen {
		c.streaming = on
	} else {
		c.filming = on
	}
	channel := c.channel
	c.mu.Unlock()
	return c.client.UpdateVoiceState(ctx, c.state(fluxer.Set(channel)))
}

// Survives a change of the voice server: track publishes anew in every new room.
type output struct {
	c      *Connection
	name   string
	mime   string
	source livekit.TrackSource
	opts   VideoOptions

	room  *lksdk.Room
	local *lksdk.LocalTrack
	sid   string

	// only encrypted VP9, see vp9.go
	sealed  *vp9Sealed
	enc     types.FrameEncryptor
	packets rtp.Packetizer

	wanted chan struct{} // a viewer requests a key frame
}

func (o *output) track(ctx context.Context) (*lksdk.LocalTrack, error) {
	o.c.mu.Lock()
	room, crypt := o.c.room, o.c.crypt
	o.c.mu.Unlock()
	if o.local != nil && o.room == room {
		return o.local, nil
	}
	// Without permission the SDK waits silently until the timeout, so check first.
	if !mayPublish(room, o.source) {
		return nil, ErrListener
	}
	capability := webrtc.RTPCodecCapability{MimeType: o.mime, ClockRate: 90000}
	switch o.mime {
	case webrtc.MimeTypeOpus:
		capability.ClockRate, capability.Channels = 48000, 2
	case webrtc.MimeTypeH264:
		capability.SDPFmtpLine = "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f"
	}
	options := []lksdk.LocalTrackOptions{lksdk.WithRTCPHandler(func(p rtcp.Packet) {
		switch p.(type) {
		case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
			select {
			case o.wanted <- struct{}{}:
			default:
			}
		}
	})}
	pub := &lksdk.TrackPublicationOptions{Name: o.name, Source: o.source, VideoWidth: o.opts.Width, VideoHeight: o.opts.Height}
	o.sealed, o.enc = nil, nil
	if crypt != nil {
		enc, err := crypt.encryptor(o.mime)
		if err != nil {
			return nil, err
		}
		pub.Encryption = livekit.Encryption_GCM
		if o.mime == webrtc.MimeTypeVP9 {
			o.sealed, o.enc = newVP9Sealed(), enc
			o.packets = rtp.NewPacketizer(1200, 0, 0, o.sealed, rtp.NewRandomSequencer(), capability.ClockRate)
		} else {
			options = append(options, lksdk.WithFrameEncryptor(enc))
		}
	}
	local, err := lksdk.NewLocalSampleTrack(capability, options...)
	if err != nil {
		return nil, err
	}
	bound := make(chan struct{}, 1)
	local.OnBind(func() {
		select {
		case bound <- struct{}{}:
		default:
		}
	})
	p, err := room.LocalParticipant.PublishTrack(local, pub)
	if err != nil {
		return nil, fmt.Errorf("voice: start stream: %w", err)
	}
	select { // before that, the SDK would silently drop frames
	case <-bound:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-o.c.done:
		return nil, o.c.Err()
	case <-time.After(joinTimeout):
		return nil, ErrTimeout
	}
	o.room, o.local, o.sid = room, local, p.SID()
	return local, nil
}

func (o *output) write(ctx context.Context, data []byte, d time.Duration) error {
	local, err := o.track(ctx)
	if err != nil {
		return err
	}
	if o.sealed == nil {
		return local.WriteSample(media.Sample{Data: data, Duration: d}, nil)
	}
	if err := o.sealed.prepare(data); err != nil {
		return err
	}
	if data, err = o.enc.EncryptFrame(data); err != nil {
		return err
	}
	for _, p := range o.packets.Packetize(data, uint32(d.Seconds()*90000)) {
		if err := local.WriteRTP(p, nil); err != nil {
			return err
		}
	}
	return nil
}

func (o *output) close() {
	if o.local != nil {
		_ = o.room.LocalParticipant.UnpublishTrack(o.sid)
		_ = o.local.Close()
	}
}

func (c *Connection) pace(ctx context.Context, out *output, next func() ([]byte, time.Duration, error)) error {
	due := time.Now()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		data, d, err := next()
		if errors.Is(err, io.EOF) {
			// Let the last picture arrive before the track disappears.
			select {
			case <-timer.C:
			case <-ctx.Done():
			case <-c.done:
			}
			return nil
		}
		if err != nil {
			return err
		}
		select {
		case <-timer.C:
		case <-ctx.Done():
			return ctx.Err()
		case <-c.done:
			return c.Err()
		}
		if err := out.write(ctx, data, d); err != nil {
			return err
		}
		// Relative to the clock instead of the last frame, so delays don't add up.
		due = due.Add(d)
		if late := time.Since(due); late > 200*time.Millisecond {
			due = time.Now() // after a long gap, don't catch up all at once
		}
		timer.Reset(time.Until(due))
	}
}

// --- IVF ---

type ivfSource struct {
	r       *bufio.Reader
	codec   Codec
	header  [12]byte
	picture []byte
	unit    time.Duration
	pending []byte
	stamp   uint64
	started bool
}

// NewIVFSource reads VP8, VP9 or AV1 from an IVF stream.
func NewIVFSource(r io.Reader) (VideoSource, error) {
	s := &ivfSource{r: bufio.NewReaderSize(r, 64<<10)}
	var h [32]byte
	if _, err := io.ReadFull(s.r, h[:]); err != nil || string(h[:4]) != "DKIF" {
		return nil, ErrNotVideo
	}
	switch string(h[8:12]) {
	case "VP80":
		s.codec = VP8
	case "VP90":
		s.codec = VP9
	case "AV01":
		s.codec = AV1
	default:
		return nil, ErrNotVideo
	}
	rate, scale := binary.LittleEndian.Uint32(h[16:]), binary.LittleEndian.Uint32(h[20:])
	if rate == 0 || scale == 0 {
		return nil, ErrNotVideo
	}
	s.unit = time.Duration(float64(time.Second) * float64(scale) / float64(rate))
	return s, nil
}

func (s *ivfSource) Codec() Codec { return s.codec }

// Reads one picture ahead, because only its timestamp reveals the duration.
func (s *ivfSource) NextPicture() ([]byte, time.Duration, error) {
	if !s.started {
		s.started = true
		if err := s.read(); err != nil {
			return nil, 0, err
		}
	}
	if s.pending == nil {
		return nil, 0, io.EOF
	}
	s.picture = append(s.picture[:0], s.pending...)
	stamp := s.stamp
	d := s.unit
	if err := s.read(); err == nil && s.stamp > stamp {
		d = time.Duration(s.stamp-stamp) * s.unit
	}
	return s.picture, d, nil
}

func (s *ivfSource) read() error {
	if _, err := io.ReadFull(s.r, s.header[:]); err != nil {
		s.pending = nil
		return io.EOF
	}
	n := int(binary.LittleEndian.Uint32(s.header[:]))
	if n > 32<<20 {
		s.pending = nil
		return ErrNotVideo
	}
	if cap(s.pending) < n || s.pending == nil {
		s.pending = make([]byte, n)
	}
	s.pending = s.pending[:n]
	s.stamp = binary.LittleEndian.Uint64(s.header[4:])
	if _, err := io.ReadFull(s.r, s.pending); err != nil {
		s.pending = nil
		return io.EOF
	}
	return nil
}

// --- H.264 and H.265 ---

type nalSource struct {
	codec   Codec
	r       *bufio.Reader
	d       time.Duration
	nal     []byte // next NAL unit with start code, already read
	picture []byte
	begun   bool
	end     bool
}

// NewH264Source reads an H.264 stream in Annex B format. fps is the frame rate,
// because the stream itself does not state it reliably.
func NewH264Source(r io.Reader, fps float64) VideoSource { return newNALSource(r, fps, H264) }

// NewH265Source reads an H.265 stream (HEVC), like NewH264Source.
func NewH265Source(r io.Reader, fps float64) VideoSource { return newNALSource(r, fps, H265) }

func newNALSource(r io.Reader, fps float64, codec Codec) VideoSource {
	if fps <= 0 {
		fps = 30
	}
	return &nalSource{codec: codec, r: bufio.NewReaderSize(r, 64<<10), d: time.Duration(float64(time.Second) / fps)}
}

func (s *nalSource) Codec() Codec { return s.codec }

func (s *nalSource) classify(nal []byte) (slice, begins bool) {
	if s.codec == H265 {
		kind := nal[0] >> 1 & 0x3f
		slice = kind < 32
		// 32–35: parameters and delimiters, 39: extra data before the picture
		return slice, slice && len(nal) > 2 && nal[2]&0x80 != 0 || kind >= 32 && kind <= 35 || kind == 39
	}
	kind := nal[0] & 0x1f
	slice = kind == 1 || kind == 5
	return slice, slice && len(nal) > 1 && nal[1]&0x80 != 0 || kind >= 6 && kind <= 9
}

func (s *nalSource) NextPicture() ([]byte, time.Duration, error) {
	s.picture = s.picture[:0]
	hasSlice := false
	for {
		if s.nal == nil {
			if s.end {
				break
			}
			nal, err := s.next()
			if err != nil && !errors.Is(err, io.EOF) {
				return nil, 0, err
			}
			s.end = err != nil
			if len(nal) == 0 {
				continue
			}
			s.nal = nal
		}
		slice, begins := s.classify(s.nal)
		if hasSlice && begins {
			return s.picture, s.d, nil
		}
		s.picture = append(append(s.picture, 0, 0, 0, 1), s.nal...)
		hasSlice = hasSlice || slice
		s.nal = nil
	}
	if !hasSlice {
		return nil, 0, io.EOF
	}
	return s.picture, s.d, nil
}

func (s *nalSource) next() ([]byte, error) {
	var nal []byte
	zeros := 0
	for {
		b, err := s.r.ReadByte()
		if err != nil {
			if !s.begun {
				return nil, io.EOF
			}
			return nal, io.EOF
		}
		if b == 1 && zeros >= 2 {
			if !s.begun {
				s.begun, zeros, nal = true, 0, nil
				continue
			}
			for len(nal) > 0 && nal[len(nal)-1] == 0 { // zeros belong to the start code
				nal = nal[:len(nal)-1]
			}
			return nal, nil
		}
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
		if len(nal) > 32<<20 {
			return nil, ErrNotVideo
		}
		nal = append(nal, b)
	}
}

// The server only offers a stream once pictures flow. Without a still (at most
// 1.5 seconds) everyone would miss the beginning.
func (c *Connection) leadIn(ctx context.Context, out, sound *output, src VideoSource) (func() ([]byte, time.Duration, error), error) {
	if !c.others() {
		return src.NextPicture, nil
	}
	first, _, err := src.NextPicture()
	if errors.Is(err, io.EOF) {
		return src.NextPicture, nil
	}
	if err != nil {
		return nil, err
	}
	const step = 100 * time.Millisecond
	// Silence for the audio, so that it is connected as well.
	silence := []byte{0xf8, 0xff, 0xfe}
	for range 15 {
		if sound != nil {
			if err := sound.write(ctx, silence, 20*time.Millisecond); err != nil {
				return nil, err
			}
		}
		if err := out.write(ctx, first, step); err != nil {
			return nil, err
		}
		select {
		case <-out.wanted:
			// This key frame was for the viewer; playback continues right away.
			return src.NextPicture, out.write(ctx, first, step)
		case <-time.After(step):
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-c.done:
			return nil, c.Err()
		}
	}
	return src.NextPicture, nil
}
