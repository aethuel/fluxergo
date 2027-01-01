package voice

import (
	"bufio"
	"errors"
	"io"
)

// webmSource reads Opus from WebM and Matroska, the format of browsers and of YouTube.
type webmSource struct {
	r       *bufio.Reader
	track   uint64 // the first one with Opus
	current uint64 // the track that is described at the moment
	isOpus  bool
	packets [][]byte
}

// The parts of a file that matter. Everything else is skipped.
const (
	webmHead       = 0x1A45DFA3
	webmSegment    = 0x18538067
	webmTracks     = 0x1654AE6B
	webmTrack      = 0xAE
	webmTrackID    = 0xD7
	webmCodec      = 0x86
	webmCluster    = 0x1F43B675
	webmBlockGroup = 0xA0
	webmBlock      = 0xA1
	webmSimple     = 0xA3
	webmUnknown    = 1<<56 - 1 // the size is only known at the end
)

var errWebm = errors.New("voice: not a WebM file with Opus")

func newWebmSource(r io.Reader) (*webmSource, error) {
	s := &webmSource{r: bufio.NewReaderSize(r, 16)} // the smallest there is, sniff must not look far ahead
	if id, size, err := s.element(); err != nil || id != webmHead || size > 1000 {
		return nil, errWebm
	} else if _, err := io.CopyN(io.Discard, s.r, int64(size)); err != nil {
		return nil, errWebm
	}
	return s, s.find()
}

// find goes on until it knows which track to play.
func (s *webmSource) find() error {
	for s.track == 0 {
		id, size, err := s.element()
		if err != nil || id == webmCluster {
			return errWebm
		}
		if err := s.part(id, size); err != nil {
			return errWebm
		}
	}
	return nil
}

func (s *webmSource) NextFrame() ([]byte, error) {
	for len(s.packets) == 0 {
		id, size, err := s.element()
		if err != nil {
			return nil, io.EOF // a recording that was cut off is as good as one that has ended
		}
		if err := s.part(id, size); err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
				return nil, io.EOF
			}
			return nil, err
		}
	}
	p := s.packets[0]
	s.packets = s.packets[1:]
	return p, nil
}

// element reads the head of the next part. Its content follows.
func (s *webmSource) element() (id, size uint64, err error) {
	if id, err = s.number(true); err == nil {
		size, err = s.number(false)
	}
	return id, size, err
}

// number reads a number whose first byte tells how long it is.
func (s *webmSource) number(withMark bool) (uint64, error) {
	b, err := s.r.ReadByte()
	if err != nil {
		return 0, err
	}
	n, mark := 1, byte(0x80)
	for ; n <= 8 && b&mark == 0; n++ {
		mark >>= 1
	}
	if n > 8 {
		return 0, errWebm
	}
	v, unknown := uint64(b), b&(mark-1) == mark-1
	if !withMark {
		v &= uint64(mark - 1)
	}
	for range n - 1 {
		if b, err = s.r.ReadByte(); err != nil {
			return 0, io.ErrUnexpectedEOF
		}
		v, unknown = v<<8|uint64(b), unknown && b == 0xff
	}
	if unknown && !withMark {
		return webmUnknown, nil
	}
	return v, nil
}

func (s *webmSource) part(id, size uint64) error {
	switch id {
	case webmSegment, webmTracks, webmCluster, webmBlockGroup:
		return nil // go on inside
	case webmTrack:
		s.current, s.isOpus = 0, false
		return nil
	case webmTrackID, webmCodec, webmBlock, webmSimple:
	default:
		if size == webmUnknown {
			return errWebm
		}
		_, err := io.CopyN(io.Discard, s.r, int64(size))
		return err
	}
	if size > 1<<20 {
		if s.track == 0 || size == webmUnknown {
			return errWebm
		}
		_, err := io.CopyN(io.Discard, s.r, int64(size)) // a large picture
		return err
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(s.r, data); err != nil {
		return err
	}
	switch id {
	case webmTrackID:
		s.current = 0
		for _, b := range data {
			s.current = s.current<<8 | uint64(b)
		}
	case webmCodec:
		s.isOpus = string(data) == "A_OPUS"
	default:
		return s.block(data)
	}
	if s.track == 0 && s.isOpus && s.current != 0 {
		s.track = s.current
	}
	return nil
}

// block takes the packets out of a block. There can be several in one, "laced" in three different ways.
func (s *webmSource) block(b []byte) error {
	track, b, ok := vint(b)
	if !ok || len(b) < 3 {
		return errWebm
	}
	if track != s.track {
		return nil
	}
	lacing := b[2] >> 1 & 3
	if b = b[3:]; lacing == 0 {
		s.packets = append(s.packets, b)
		return nil
	}
	if len(b) == 0 {
		return errWebm
	}
	n := int(b[0]) // packets, without the last one
	b = b[1:]
	sizes := make([]int, 0, n)
	switch lacing {
	case 1: // each size is a sum of bytes, the last of them is not 255
		for range n {
			size := 0
			for {
				if len(b) == 0 {
					return errWebm
				}
				x := b[0]
				b, size = b[1:], size+int(x)
				if x != 255 {
					break
				}
			}
			sizes = append(sizes, size)
		}
	case 2: // all are the same
		for range n {
			sizes = append(sizes, len(b)/(n+1))
		}
	case 3: // the first size, then only the differences
		size := int64(0) // on 32 bit, an int would be too small for a broken one
		for i := range n {
			before := len(b)
			v, rest, ok := vint(b)
			if !ok {
				return errWebm
			}
			if b = rest; i == 0 {
				size = int64(v)
			} else {
				size += int64(v) - (1<<(7*(before-len(b))-1) - 1)
			}
			if size < 0 || size > int64(len(b)) {
				return errWebm
			}
			sizes = append(sizes, int(size))
		}
	}
	for _, size := range sizes {
		if size < 0 || size > len(b) {
			return errWebm
		}
		s.packets, b = append(s.packets, b[:size]), b[size:]
	}
	s.packets = append(s.packets, b)
	return nil
}

// vint is number for something that is in memory already.
func vint(b []byte) (v uint64, rest []byte, ok bool) {
	if len(b) == 0 || b[0] == 0 {
		return 0, nil, false
	}
	n, mark := 1, byte(0x80)
	for ; b[0]&mark == 0; n++ {
		mark >>= 1
	}
	if len(b) < n {
		return 0, nil, false
	}
	v = uint64(b[0] & (mark - 1))
	for _, x := range b[1:n] {
		v = v<<8 | uint64(x)
	}
	return v, b[n:], true
}
