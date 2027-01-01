package voice

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/livekit/server-sdk-go/v2/e2ee/types"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"

	"github.com/aethuel/fluxergo/rest"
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

// ErrNotVideo: the stream has no format fluxergo can send.
var ErrNotVideo = errors.New("voice: unsupported video (want H.264, H.265 or IVF with VP8, VP9, AV1)")

// VideoSource provides encoded pictures, io.EOF at the end. A source that makes its own pictures may also have the method
// KeyFrame(). It is called when somebody needs a whole picture next, one that can be shown without those before it.
type VideoSource interface {
	Codec() Codec
	// NextPicture returns a picture and how long it is shown. It is only valid
	// until the next call.
	NextPicture() ([]byte, time.Duration, error)
}

// VideoOptions describes a stream.
type VideoOptions struct {
	Screen        bool // as a screen share instead of a camera
	Width, Height int  // picture size, so that others know the area in advance. What ffmpeg converts is made to fit into it

	// Audio is the sound for the video as an Ogg Opus stream (optional). Both start together. PlayVideoFile takes the sound of the file by
	// itself where ffmpeg converts it.
	Audio io.Reader
}

// PlayVideoFile shows a file or an address with its sound until it is over. fps is how many pictures per second it gets, 30 with 0.
// All but .ivf, .h264 and .h265 needs ffmpeg. Never pass on paths or addresses people have typed: ffmpeg opens whatever they name.
func (c *VoiceConnection) PlayVideoFile(ctx context.Context, path string, fps float64, opts VideoOptions) error {
	switch ext := strings.ToLower(filepath.Ext(path)); {
	case strings.Contains(path, "://"), !slices.Contains([]string{".ivf", ".h264", ".264", ".h265", ".hevc"}, ext):
		return c.playConverted(ctx, path, fps, opts)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	var src VideoSource
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ivf":
		if src, err = NewIVFSource(f); err != nil {
			return err
		}
	case ".h264", ".264":
		src = NewH264Source(f, fps)
	default:
		src = NewH265Source(f, fps)
	}
	return c.PlayVideo(ctx, src, opts)
}

func (c *VoiceConnection) playConverted(ctx context.Context, path string, fps float64, opts VideoOptions) error {
	if err := needsFFmpeg(); err != nil {
		return err
	}
	if !strings.Contains(path, "://") {
		if _, err := os.Stat(path); err != nil { // clearer than what ffmpeg says
			return err
		}
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	if opts.Audio == nil {
		sound, out, err := soundOf(ctx, path)
		if err != nil {
			return err
		}
		if sound != nil {
			defer sound.close()
			opts.Audio = out
		}
	}
	pictures, err := convertVideo(ctx, path, fps, opts)
	if err != nil {
		return err
	}
	defer pictures.from.close()
	return c.PlayVideo(ctx, pictures, opts)
}

// moving are the pictures that come from ffmpeg.
type moving struct {
	VideoSource
	from *converter
}

func (m *moving) NextPicture() ([]byte, time.Duration, error) {
	p, d, err := m.VideoSource.NextPicture()
	if errors.Is(err, io.EOF) {
		if reason := m.from.wait(); reason != nil {
			err = reason
		}
	}
	return p, d, err
}

// convertVideo makes H.264 out of anything, because every client can show it. The usual level of it ends at 1280×720 with 30 pictures.
func convertVideo(ctx context.Context, path string, fps float64, opts VideoOptions) (*moving, error) {
	if fps <= 0 {
		fps = 30
	}
	w, h := opts.Width, opts.Height
	if w <= 0 || h <= 0 {
		w, h = 1280, 720
	}
	from, out, err := startFFmpeg(ctx, path, nil, []string{"-map", "0:v:0",
		"-vf", fmt.Sprintf("fps=%g:start_time=0,scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2", fps, w, h),
		"-c:v", "libx264", "-preset", "veryfast", "-profile:v", "baseline", "-pix_fmt", "yuv420p", "-bf", "0", "-g", fmt.Sprint(int(2 * fps)),
		"-crf", "23", "-maxrate", "4M", "-bufsize", "8M", "-f", "h264",
	})
	if err != nil {
		return nil, err
	}
	return &moving{NewH264Source(out, fps), from}, nil
}

// soundOf is the sound of a video, nil if it has none. Where the file has a gap or begins later than the picture, it gets silence, otherwise
// both would drift apart.
func soundOf(ctx context.Context, path string) (*converter, io.Reader, error) {
	c, out, err := startFFmpeg(ctx, path, nil, []string{"-map", "0:a:0?", "-vn", "-af", "aresample=async=1:first_pts=0", "-ar", "48000", "-ac", "2", "-c:a", "libopus", "-b:a", fmt.Sprint(defaultBitrate),
		"-page_duration", "20000", "-flush_packets", "1", "-f", "ogg"})
	if err != nil {
		return nil, nil, err
	}
	b := bufio.NewReader(out)
	if _, err := b.Peek(4); err == nil {
		return c, b, nil
	}
	err = c.wait()
	if err == nil || strings.Contains(err.Error(), "does not contain any stream") {
		return nil, nil, nil
	}
	return nil, nil, err
}

// reel is the camera or the screen. It stays on for a moment after a video, because Fluxer's client does not come back
// to one that goes off and on again at once.
type reel struct {
	screen     bool
	mu         sync.Mutex // only one video at a time
	round      int        // makes old timers harmless
	on         bool
	out, sound *output
}

const lingerTime = time.Second

// load prepares the reel for a video. fresh means that the others still have to notice it.
func (r *reel) load(ctx context.Context, c *VoiceConnection, codec Codec, opts VideoOptions) (fresh bool, err error) {
	if !r.on {
		r.on = true
		if err := c.setVideo(ctx, r.screen, true); err != nil {
			return false, err
		}
	}
	if o := r.out; o == nil || o.mime != string(codec) || o.opts.Width != opts.Width || o.opts.Height != opts.Height {
		r.out = &output{c: c, name: "fluxergo-video", mime: string(codec), source: livekit.TrackSource_CAMERA, opts: opts, wanted: make(chan struct{}, 1)}
		if r.screen {
			r.out.source = livekit.TrackSource_SCREEN_SHARE
		}
		if o != nil && o.shared == nil { // in a direct call the new one takes its place
			o.close()
		}
	}
	if fresh, err = r.out.open(ctx); err != nil {
		return false, err
	}
	if opts.Audio == nil {
		if r.sound != nil {
			r.sound.close()
			r.sound = nil
		}
		return fresh, nil
	}
	if r.sound == nil {
		r.sound = &output{c: c, name: "fluxergo-audio", mime: webrtc.MimeTypeOpus, source: livekit.TrackSource_MICROPHONE}
		if r.screen {
			r.sound.source = livekit.TrackSource_SCREEN_SHARE_AUDIO
		}
	}
	freshSound, err := r.sound.open(ctx)
	return fresh || freshSound, err
}

// end switches the reel off unless another video has begun since round.
func (r *reel) end(c *VoiceConnection, round int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.round == round {
		r.off(c)
	}
}

func (r *reel) off(c *VoiceConnection) {
	for _, o := range []*output{r.out, r.sound} {
		if o != nil {
			o.close()
		}
	}
	r.on, r.out, r.sound = false, nil, nil
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = c.setVideo(ctx, r.screen, false)
}

// PlayVideo sends pictures in time until src or ctx ends or the connection closes. Camera and screen work at the same
// time, but only one stream of each kind. Videos that follow each other within a second go on without a gap.
func (c *VoiceConnection) PlayVideo(ctx context.Context, src VideoSource, opts VideoOptions) error {
	ctx, stop := c.whileThere(ctx)
	defer stop()
	var audio Source
	if opts.Audio != nil {
		var err error
		if audio, err = NewOggSource(opts.Audio); err != nil {
			return err
		}
	}
	r := &c.camera
	if opts.Screen {
		r = &c.screen
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.round++
	r.screen = opts.Screen
	fresh, err := r.load(ctx, c, src.Codec(), opts)
	if err != nil {
		r.off(c)
		return err
	}
	defer func(round int) { time.AfterFunc(lingerTime, func() { r.end(c, round) }) }(r.round)

	out, sound, next := r.out, r.sound, src.NextPicture
	if fresh {
		if next, err = c.leadIn(ctx, out, sound, src); err != nil {
			return err
		}
	}
	if live, ok := src.(interface{ KeyFrame() }); ok {
		plain := next
		next = func() ([]byte, time.Duration, error) {
			select {
			case <-out.wanted:
				live.KeyFrame()
			default:
			}
			return plain()
		}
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

func (c *VoiceConnection) setVideo(ctx context.Context, screen, on bool) error {
	c.m.mu.Lock()
	if c.stay.Err() != nil { // telling it now would lead back into the channel
		defer c.m.mu.Unlock()
		return context.Cause(c.stay)
	}
	if screen {
		c.streaming = on
	} else {
		c.filming = on
	}
	channel := c.channel
	c.m.mu.Unlock()
	return c.client.UpdateVoiceState(ctx, c.update(rest.Set(channel)))
}

// Survives a change of the voice server: track publishes anew in every new room.
type output struct {
	c      *VoiceConnection
	name   string
	mime   string
	source livekit.TrackSource
	opts   VideoOptions

	room  *lksdk.Room
	local *lksdk.LocalTrack
	sid   string

	mesh   *mesh // in a direct call instead of these three
	shared *shared

	// only encrypted VP9, see vp9.go
	sealed  *vp9Sealed
	enc     types.FrameEncryptor
	packets rtp.Packetizer

	wanted chan struct{} // a viewer requests a key frame
	ear    ear           // how loud the sound is

	// only for the microphone
	using sync.Mutex
	at    time.Time // of the last packet
}

func (o *output) track(ctx context.Context) (*lksdk.LocalTrack, error) {
	o.c.m.mu.Lock()
	room, crypt := o.c.room, o.c.crypt
	o.c.m.mu.Unlock()
	if room == nil {
		return nil, ErrDisconnected
	}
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
		return nil, context.Cause(ctx)
	case <-time.After(joinTimeout):
		return nil, ErrTimeout
	}
	o.room, o.local, o.sid = room, local, p.SID()
	return local, nil
}

// line is where it belongs in a direct call.
func (o *output) line() line {
	return lineOf(o.source)
}

func lineOf(source livekit.TrackSource) line {
	switch source {
	case livekit.TrackSource_CAMERA:
		return lineCamera
	case livekit.TrackSource_SCREEN_SHARE:
		return lineScreen
	case livekit.TrackSource_SCREEN_SHARE_AUDIO:
		return lineScreenSound
	default:
		return lineMic
	}
}

// open starts the stream, in the room or in the direct call. fresh means that it was not there before.
func (o *output) open(ctx context.Context) (fresh bool, err error) {
	m := o.c.current()
	if m == nil {
		o.mesh, o.shared = nil, nil
		before := o.local
		local, err := o.track(ctx)
		return local != before, err
	}
	if o.mesh == m {
		if m.shared[o.shared.line].Load() == nil { // the sound of a video was there in the meantime
			m.share(o.shared)
		}
		return false, nil
	}
	o.room, o.local = nil, nil
	track, err := webrtc.NewTrackLocalStaticSample(capabilityOf(o.mime), o.name, "fluxergo")
	if err != nil {
		return false, err
	}
	if o.wanted == nil {
		o.wanted = make(chan struct{}, 1)
	}
	s := &shared{line: o.line(), track: track, width: o.opts.Width, height: o.opts.Height, wanted: o.wanted, heard: make(chan struct{})}
	m.share(s)
	if err := o.c.reach(ctx, m, s); err != nil {
		m.unshare(s)
		return false, err
	}
	o.mesh, o.shared = m, s
	return true, nil
}

// reach waits a moment until somebody is on the line, otherwise they would miss the beginning.
func (c *VoiceConnection) reach(ctx context.Context, m *mesh, s *shared) error {
	t := time.NewTimer(2 * time.Second)
	defer t.Stop()
	for {
		up, _, _, changed := m.status()
		refused := 0
		m.wait(func() { refused = s.refused })
		switch {
		case up == 0:
			return nil
		case refused >= up:
			return ErrFormat
		}
		select {
		case <-s.heard:
			return nil
		case <-changed:
		case <-t.C:
			return nil
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
}

// begin opens the stream and sends silence until somebody hears it, for at most a second. Otherwise the others would miss the
// beginning, because they only connect to a stream that is already sending.
func (o *output) begin(ctx context.Context) error {
	o.using.Lock() // the subscription before may not be done yet
	defer o.using.Unlock()
	if _, err := o.open(ctx); err != nil {
		return err
	}
	t := time.NewTicker(frameTime)
	defer t.Stop()
	if o.isWatched() || !o.c.awaited() {
		return nil
	}
	for n, ready := 0, 0; n < 50 && ready < 10; n++ { // a little longer than needed, for those who are slower
		if o.isWatched() {
			ready++
		}
		if err := o.say(ctx, SilenceFrame, frameTime, time.Now()); err != nil {
			return err
		}
		select {
		case <-t.C:
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	return nil
}

// send is write for the microphone. at is when it should be heard, so that a pause stays one.
func (o *output) send(ctx context.Context, packet []byte, d time.Duration, at time.Time) error {
	o.using.Lock()
	defer o.using.Unlock()
	return o.say(ctx, packet, d, at)
}

func (o *output) say(ctx context.Context, packet []byte, d time.Duration, at time.Time) error {
	if o.c.muted() {
		return nil
	}
	if !o.at.IsZero() && !at.After(o.at) {
		at = o.at.Add(d)
	}
	o.at = at
	return o.write(ctx, packet, d)
}

func (o *output) write(ctx context.Context, data []byte, d time.Duration) error {
	if _, err := o.open(ctx); err != nil {
		return err
	}
	if o.shared != nil {
		return o.shared.track.WriteSample(media.Sample{Data: data, Duration: d})
	}
	local, err := o.track(ctx)
	if err != nil {
		return err
	}
	if o.sealed == nil {
		var more *lksdk.SampleWriteOptions
		if o.mime == webrtc.MimeTypeOpus {
			more = &lksdk.SampleWriteOptions{AudioLevel: new(o.ear.level(data))}
		}
		return local.WriteSample(media.Sample{Data: data, Duration: d, Timestamp: o.at}, more)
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

// isWatched reports whether somebody receives the stream.
func (o *output) isWatched() bool {
	if o.shared != nil {
		select {
		case <-o.shared.heard:
			return true
		default:
			return false
		}
	}
	o.c.m.mu.Lock()
	defer o.c.m.mu.Unlock()
	return o.c.watched[o.local]
}

func (o *output) close() {
	if o.shared != nil {
		o.mesh.unshare(o.shared)
	}
	if o.local != nil {
		_ = o.room.LocalParticipant.UnpublishTrack(o.sid)
		_ = o.local.Close()
	}
}

func (c *VoiceConnection) pace(ctx context.Context, out *output, next func() ([]byte, time.Duration, error)) error {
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
			}
			return nil
		}
		if err != nil {
			return err
		}
		select {
		case <-timer.C:
		case <-ctx.Done():
			return context.Cause(ctx)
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

const maxPicture = 32 << 20 // more is no picture but a broken file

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
	size := binary.LittleEndian.Uint32(s.header[:])
	if size > maxPicture {
		s.pending = nil
		return ErrNotVideo
	}
	n := int(size)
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
		if len(s.picture)+len(s.nal) > maxPicture {
			return nil, 0, ErrNotVideo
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
		if len(nal) > maxPicture {
			return nil, ErrNotVideo
		}
		nal = append(nal, b)
	}
}

// leadIn shows the first picture until somebody watches, for at most 1.5 seconds. The server only offers a stream once
// pictures flow, so everybody would miss the beginning otherwise.
func (c *VoiceConnection) leadIn(ctx context.Context, out, sound *output, src VideoSource) (func() ([]byte, time.Duration, error), error) {
	if !c.awaited() {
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
	for n, watched := 0, 0; n < 15 && watched < 3; n++ { // a little longer than needed, for those who are slower
		if sound != nil {
			if err := sound.write(ctx, SilenceFrame, frameTime); err != nil {
				return nil, err
			}
		}
		if err := out.write(ctx, first, step); err != nil {
			return nil, err
		}
		if out.isWatched() && (sound == nil || sound.isWatched()) {
			watched++
		}
		select {
		case <-time.After(step):
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}
	return src.NextPicture, nil
}
