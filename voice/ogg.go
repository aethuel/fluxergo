package voice

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"time"
)

// Source provides Opus frames for playback, io.EOF at the end.
type Source interface {
	// NextFrame returns one Opus frame. It is only valid until the next call.
	NextFrame() ([]byte, error)
}

// ErrNotOpus: the file is not Ogg with Opus audio.
var ErrNotOpus = errors.New("voice: not an Ogg Opus file (convert it: ffmpeg -i music.mp3 -c:a libopus music.ogg)")

const maxPacket = 64 << 10 // Opus itself allows about 61 KB

// RFC 3533 and RFC 7845. Only the current packet is held in memory.
type oggSource struct {
	r        *bufio.Reader
	header   [27]byte
	segments []byte // segment lengths of the current page not read yet
	table    [255]byte
	packet   []byte
	stream   uint32 // the number of the sound
	pages    int    // of this stream so far
}

// NewOggSource reads an Ogg Opus file or stream.
func NewOggSource(r io.Reader) (Source, error) {
	s := &oggSource{r: bufio.NewReaderSize(r, 8<<10)}
	head, err := s.next()
	if err != nil || !bytes.HasPrefix(head, []byte("OpusHead")) {
		return nil, ErrNotOpus
	}
	if _, err := s.next(); err != nil { // OpusTags
		return nil, ErrNotOpus
	}
	return s, nil
}

func (s *oggSource) NextFrame() ([]byte, error) {
	for {
		p, err := s.next()
		// Radio stations begin a new stream with every song.
		if err != nil || len(p) > 0 && !bytes.HasPrefix(p, []byte("OpusHead")) && !bytes.HasPrefix(p, []byte("OpusTags")) {
			return p, err
		}
	}
}

func (s *oggSource) next() ([]byte, error) {
	s.packet = s.packet[:0]
	for {
		if len(s.segments) == 0 {
			if err := s.page(); err != nil {
				return nil, err
			}
			continue
		}
		n := int(s.segments[0])
		s.segments = s.segments[1:]
		start := len(s.packet)
		if start+n <= maxPacket {
			s.packet = append(s.packet, make([]byte, n)...)
			if _, err := io.ReadFull(s.r, s.packet[start:]); err != nil {
				return nil, io.ErrUnexpectedEOF
			}
		} else if !bytes.HasPrefix(s.packet, []byte("OpusTags")) {
			return nil, ErrNotOpus
		} else if _, err := s.r.Discard(n); err != nil { // tags may contain a large cover, nobody needs it
			return nil, io.ErrUnexpectedEOF
		}
		if n < 255 { // shorter segments end a packet, even across pages
			return s.packet, nil
		}
	}
}

// page goes to the next page of the sound. A file may also hold a cover or a video as a stream of its own.
func (s *oggSource) page() error {
	for {
		if n, err := io.ReadFull(s.r, s.header[:]); n > 0 && errors.Is(err, io.ErrUnexpectedEOF) {
			return io.EOF // a recording that was cut off is as good as one that has ended
		} else if err != nil {
			return err
		}
		if string(s.header[:4]) != "OggS" {
			return ErrNotOpus
		}
		s.segments = s.table[:s.header[26]]
		if _, err := io.ReadFull(s.r, s.segments); err != nil {
			return err
		}
		stream := binary.LittleEndian.Uint32(s.header[14:])
		if s.pages > 0 && stream == s.stream {
			s.pages++
			return nil
		}
		// A second sound beside the first begins right after its first page and is skipped. If its tags come before ours, it is the
		// next song, and the one before had only that page.
		head, _ := s.r.Peek(8)
		switch {
		case s.pages == 0, s.pages > 1 && string(head) == "OpusHead":
			s.stream, s.pages = stream, 1
			return nil
		case s.pages == 1 && string(head) == "OpusTags":
			s.stream, s.pages = stream, 2
			return nil
		}
		size := 0
		for _, n := range s.segments {
			size += int(n)
		}
		s.segments = nil
		if _, err := s.r.Discard(size); err != nil {
			return io.ErrUnexpectedEOF
		}
	}
}

// RFC 6716, section 3.1
func frameDuration(p []byte) time.Duration {
	if len(p) == 0 {
		return 0
	}
	config, code := p[0]>>3, p[0]&3
	var frame time.Duration
	switch {
	case config < 12: // SILK
		frame = []time.Duration{10, 20, 40, 60}[config&3] * time.Millisecond
	case config < 16: // Hybrid
		frame = []time.Duration{10, 20}[config&1] * time.Millisecond
	default: // CELT
		frame = []time.Duration{2500, 5000, 10000, 20000}[config&3] * time.Microsecond
	}
	switch code {
	case 0:
		return frame
	case 1, 2:
		return 2 * frame
	}
	if len(p) < 2 {
		return 0
	}
	return time.Duration(p[1]&0x3f) * frame
}

type oggWriter struct {
	w       io.Writer
	serial  uint32
	seq     uint32
	granule uint64
	buf     []byte
}

func newOggWriter(w io.Writer, serial uint32) (*oggWriter, error) {
	o := &oggWriter{w: w, serial: serial}
	head := append([]byte("OpusHead"), 1, 2, 0, 0, 0x80, 0xbb, 0, 0, 0, 0, 0)
	if err := o.page(head, 2); err != nil {
		return nil, err
	}
	tags := append([]byte("OpusTags"), 6, 0, 0, 0)
	tags = append(tags, "fluxergo"...)
	return o, o.page(append(tags, 0, 0, 0, 0), 0)
}

func (o *oggWriter) write(packet []byte, d time.Duration) error {
	o.granule += uint64(d * 48 / time.Millisecond)
	return o.page(packet, 0)
}

func (o *oggWriter) page(packet []byte, flags byte) error {
	return o.pageOf(packet, flags, len(packet)/255+1, func(b []byte) []byte {
		for range len(packet) / 255 {
			b = append(b, 255)
		}
		return append(b, byte(len(packet)%255))
	})
}

// silence writes n packets of silence, many of them in one page.
func (o *oggWriter) silence(n int) error {
	for ; n > 0; n -= 50 {
		few := min(n, 50)
		o.granule += uint64(few) * 960
		err := o.pageOf(bytes.Repeat(SilenceFrame, few), 0, few, func(b []byte) []byte {
			return append(b, bytes.Repeat([]byte{byte(len(SilenceFrame))}, few)...)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (o *oggWriter) pageOf(data []byte, flags byte, segments int, table func([]byte) []byte) error {
	b := append(o.buf[:0], "OggS\x00"...)
	b = append(b, flags)
	b = binary.LittleEndian.AppendUint64(b, o.granule)
	b = binary.LittleEndian.AppendUint32(b, o.serial)
	b = binary.LittleEndian.AppendUint32(b, o.seq)
	b = append(table(append(b, 0, 0, 0, 0, byte(segments))), data...)
	binary.LittleEndian.PutUint32(b[22:], oggCRC(b))
	o.seq++
	o.buf = b
	_, err := o.w.Write(b)
	return err
}

var crcTable = func() (t [256]uint32) {
	for i := range t {
		r := uint32(i) << 24
		for range 8 {
			if r&0x80000000 != 0 {
				r = r<<1 ^ 0x04c11db7
			} else {
				r <<= 1
			}
		}
		t[i] = r
	}
	return t
}()

func oggCRC(b []byte) (crc uint32) {
	for _, x := range b {
		crc = crc<<8 ^ crcTable[byte(crc>>24)^x]
	}
	return crc
}
