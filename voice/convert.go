package voice

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/opus"
)

const (
	sampleRate = 48000
	channels   = 2
	frameSize  = sampleRate / 50 * channels // numbers in 20 ms
	sniffSize  = 64 << 10
)

// --- Formats ---

// sniff finds out what is in there without taking anything away.
func sniff(b *bufio.Reader) InputType {
	head, _ := b.Peek(4)
	switch {
	case string(head) == "OggS":
		if head, _ = b.Peek(36); bytes.HasSuffix(head, []byte("OpusHead")) { // right after a header with one entry
			return StreamType.OggOpus
		}
	case bytes.Equal(head, []byte{0x1a, 0x45, 0xdf, 0xa3}):
		if _, err := newWebmSource(&peeker{b: b}); err == nil {
			return StreamType.WebmOpus
		}
	}
	return StreamType.Arbitrary
}

// peeker reads without taking anything away.
type peeker struct {
	b *bufio.Reader
	n int
}

func (p *peeker) Read(out []byte) (int, error) {
	all, err := p.b.Peek(p.n + len(out))
	n := copy(out, all[min(p.n, len(all)):])
	p.n += n
	if n > 0 {
		err = nil
	}
	return n, err
}

func read(kind InputType, r io.Reader, c io.Closer) (sounds, error) {
	var src Source
	var err error
	switch kind {
	case StreamType.OggOpus:
		src, err = NewOggSource(r)
	case StreamType.WebmOpus:
		src, err = newWebmSource(r)
	case StreamType.Raw:
		return &numbersFrom{r: r, closer: c}, nil
	default:
		err = fmt.Errorf("voice: unknown input type %q", kind)
	}
	if err != nil {
		if c != nil {
			_ = c.Close()
		}
		return nil, err
	}
	return &packets{Source: src, closer: c}, nil
}

// packets are sounds that are Opus already.
type packets struct {
	Source
	closer io.Closer
	once   sync.Once
}

func (p *packets) next() (sound, error) {
	for {
		b, err := p.NextFrame()
		if err != nil {
			return sound{}, err
		}
		if frameDuration(b) > 0 {
			return sound{opus: bytes.Clone(b)}, nil
		}
	}
}

func (p *packets) close() {
	p.once.Do(func() {
		if p.closer != nil {
			_ = p.closer.Close()
		}
	})
}

// numbersFrom reads sound without any header.
type numbersFrom struct {
	r      io.Reader
	closer io.Closer
	once   sync.Once
	b      [2 * frameSize]byte
	end    bool
}

func (s *numbersFrom) next() (sound, error) {
	if s.end {
		return sound{}, io.EOF
	}
	n, err := io.ReadFull(s.r, s.b[:])
	if errors.Is(err, io.ErrUnexpectedEOF) {
		s.end, err = true, nil
	}
	if n /= 2 * channels; err != nil || n == 0 {
		return sound{}, err
	}
	raw := make([]float32, n*channels)
	for i := range raw {
		raw[i] = float32(int16(binary.LittleEndian.Uint16(s.b[2*i:]))) / 32768
	}
	return sound{raw: raw}, nil
}

func (s *numbersFrom) close() {
	s.once.Do(func() {
		if s.closer != nil {
			_ = s.closer.Close()
		}
	})
}

// feed remembers how an io.Reader ended. The formats cannot tell whether a recording was cut off or a connection broke.
type feed struct {
	io.Reader
	broken atomic.Pointer[error]
	once   sync.Once
}

func (f *feed) Read(p []byte) (int, error) {
	n, err := f.Reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		f.broken.Store(&err)
	}
	return n, err
}

// reason is io.EOF unless it broke.
func (f *feed) reason() error {
	if err := f.broken.Load(); err != nil {
		return *err
	}
	return io.EOF
}

func (f *feed) close() {
	f.once.Do(func() {
		if c := closerOf(f.Reader); c != nil {
			_ = c.Close()
		}
	})
}

// --- ffmpeg ---

// converter is a running ffmpeg.
type converter struct {
	sounds
	cmd    *exec.Cmd
	errors *tail
	from   string
	once   sync.Once
	err    error
}

// convert lets ffmpeg turn anything into Opus, or into numbers if the volume has to be changed anyway.
func convert(ctx context.Context, from string, in io.Reader, bitrate int, raw bool) (sounds, error) {
	args := []string{"-map", "0:a:0", "-ar", "48000", "-ac", "2"}
	if raw {
		args = append(args, "-f", "s16le")
	} else {
		args = append(args, "-c:a", "libopus", "-b:a", fmt.Sprint(bitrate), "-page_duration", "20000", "-flush_packets", "1", "-f", "ogg")
	}
	c, out, err := startFFmpeg(ctx, from, in, args)
	if err != nil {
		return nil, err
	}
	if raw {
		c.sounds = &numbersFrom{r: bufio.NewReaderSize(out, 4*frameSize)}
		return c, nil
	}
	if c.sounds, err = read(StreamType.OggOpus, out, nil); err != nil { // it said something else than sound
		if reason := c.wait(); reason != nil {
			err = reason
		}
		return nil, err
	}
	return c, nil
}

// startFFmpeg starts ffmpeg with these options for what comes out.
func startFFmpeg(ctx context.Context, from string, in io.Reader, output []string) (*converter, io.Reader, error) {
	args := []string{"-hide_banner", "-loglevel", "error"}
	if in == nil {
		args = append(args, "-nostdin")
	}
	if strings.HasPrefix(from, "http://") || strings.HasPrefix(from, "https://") {
		args = append(args, "-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_delay_max", "5")
	}
	args = append(append(args, "-i", from), append(output, "pipe:1")...)
	c := &converter{cmd: exec.CommandContext(ctx, FFmpegPath, args...), errors: &tail{}, from: from}
	c.cmd.Stdin, c.cmd.Stderr, c.cmd.WaitDelay = in, c.errors, 3*time.Second
	out, err := c.cmd.StdoutPipe()
	if err == nil {
		err = c.cmd.Start()
	}
	if err != nil {
		return nil, nil, fmt.Errorf("ffmpeg: %w", err)
	}
	return c, out, nil
}

func (c *converter) next() (sound, error) {
	s, err := c.sounds.next()
	if errors.Is(err, io.EOF) {
		if reason := c.wait(); reason != nil {
			err = reason
		}
	}
	return s, err
}

func (c *converter) wait() error {
	c.once.Do(func() {
		if err := c.cmd.Wait(); err != nil {
			if text := c.errors.text(); text != "" {
				err = errors.New(text)
			}
			c.err = fmt.Errorf("ffmpeg: %s: %w", c.from, err)
		}
	})
	return c.err
}

func (c *converter) close() {
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	_ = c.wait()
}

// tail keeps the end of what a program says.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.b = append(t.b, p...); len(t.b) > 500 {
		t.b = t.b[len(t.b)-500:]
	}
	return len(p), nil
}

func (t *tail) text() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.b))
}

// --- Volume ---

// coder turns sound into Opus packets of 20 ms, as loud as it should be.
type coder struct {
	bitrate int
	used    bool
	dec     opus.Decoder
	enc     *opus.Encoder
	raw     []float32 // not converted yet
	buffer  []float32
	volume  float32 // of the last number
	fresh   bool
	packet  [1276]byte // the largest there is
}

// begin prepares the coder. recent are the packets before the first one it gets.
func (c *coder) begin(recent [][]byte) (err error) {
	if c.used {
		return nil
	}
	c.used, c.fresh = true, len(recent) == 0
	c.volume = 1
	if c.dec, err = opus.NewDecoderWithOutput(sampleRate, channels); err != nil {
		return err
	}
	if c.enc, err = opus.NewEncoder(opus.WithChannels(channels), opus.WithBitrate(c.bitrate), opus.WithComplexity(9)); err != nil {
		return err
	}
	c.buffer = make([]float32, sampleRate/1000*120*channels) // the longest packet there is
	// Whoever listens still has the last packets in their decoder. Without having gone through the same, the first new one would crackle.
	for _, p := range recent {
		n, err := c.dec.DecodeToFloat32(p, c.buffer)
		if err != nil {
			return fmt.Errorf("opus: %w", err)
		}
		c.raw = append(c.raw, c.buffer[:n*channels]...)
		if _, err := c.encode(); err != nil {
			return err
		}
	}
	c.raw = c.raw[:0]
	return nil
}

func (c *coder) put(s sound, volume float64) ([][]byte, error) {
	raw := s.raw
	if s.opus != nil {
		n, err := c.dec.DecodeToFloat32(s.opus, c.buffer)
		if err != nil {
			return nil, fmt.Errorf("opus: %w", err)
		}
		raw = c.buffer[:n*channels]
	}
	to := float32(volume)
	if c.fresh {
		c.volume, c.fresh = to, false
	}
	// A volume that jumps would crackle, so it takes one piece to get there.
	step := (to - c.volume) / float32(max(len(raw)/channels, 1))
	for i := 0; i+1 < len(raw); i += channels {
		c.volume += step
		c.raw = append(c.raw, limit(raw[i]*c.volume), limit(raw[i+1]*c.volume))
	}
	c.volume = to
	return c.encode()
}

func limit(x float32) float32 { return max(-1, min(1, x)) }

func (c *coder) encode() (out [][]byte, err error) {
	done := 0
	for ; len(c.raw)-done >= frameSize; done += frameSize {
		n, err := c.enc.EncodeFloat32(c.raw[done:done+frameSize], c.packet[:])
		if err != nil {
			return nil, fmt.Errorf("opus: %w", err)
		}
		out = append(out, bytes.Clone(c.packet[:n]))
	}
	c.raw = c.raw[:copy(c.raw, c.raw[done:])]
	return out, nil
}

// rest converts what is left at the end and does not fill a packet.
func (c *coder) rest() [][]byte {
	if !c.used || len(c.raw) == 0 {
		return nil
	}
	c.raw = append(c.raw, make([]float32, frameSize-len(c.raw))...)
	out, _ := c.encode()
	return out
}
