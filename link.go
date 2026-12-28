package fluxer

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"sync"

	"github.com/coder/websocket"
	"github.com/klauspost/compress/zstd"
)

const readLimit = 64 << 20 // GUILD_CREATE of large guilds is far above the default limit

type buffer struct{ bytes.Buffer }

var buffers = sync.Pool{New: func() any { return new(buffer) }}

func (b *buffer) release() {
	if b.Cap() <= 1<<20 { // don't hold on to single huge buffers
		buffers.Put(b)
	}
}

type outFrame struct {
	Op   int `json:"op"`
	Data any `json:"d"`
}

// link is a single WebSocket connection.
type link struct {
	conn   *websocket.Conn
	zip    *inflater // set if the server compresses what it sends
	packed bytes.Buffer
}

func (l *link) read(ctx context.Context, buf *buffer) (frame, error) {
	typ, r, err := l.conn.Reader(ctx)
	if err != nil {
		return frame{}, err
	}
	buf.Reset()
	if typ == websocket.MessageText {
		if _, err := buf.ReadFrom(r); err != nil {
			return frame{}, err
		}
		return parseFrame(buf.Bytes())
	}
	if l.packed.Reset(); l.packed.Cap() > 1<<20 {
		l.packed = bytes.Buffer{}
	}
	if _, err := l.packed.ReadFrom(r); err != nil {
		return frame{}, err
	}
	if l.zip == nil {
		l.zip = &inflater{}
	}
	if err := l.zip.unpack(l.packed.Bytes(), buf); err != nil {
		return frame{}, err
	}
	return parseFrame(buf.Bytes())
}

func (l *link) write(ctx context.Context, op int, data any) error {
	return l.send(ctx, op, data, false)
}

// send: first is the login. Only afterwards others can send, too.
func (l *link) send(ctx context.Context, op int, data any, first bool) error {
	b, err := jsonv2.Marshal(outFrame{op, data})
	if err != nil {
		return err
	}
	if l.zip == nil {
		return l.conn.Write(ctx, websocket.MessageText, b)
	}
	return l.conn.Write(ctx, websocket.MessageBinary, stored(b, first))
}

const maxBlock = 128 << 10 // of zstd

// stored wraps a message into zstd without making it smaller. Our own ones are tiny.
func stored(b []byte, first bool) []byte {
	var out []byte
	if first { // begins the stream: magic number, no options, a window of 128 KB
		out = []byte{0x28, 0xB5, 0x2F, 0xFD, 0x00, 0x38}
	}
	for len(b) > 0 {
		n := min(len(b), maxBlock)
		h := n << 3
		out = append(append(out, byte(h), byte(h>>8), byte(h>>16)), b[:n]...)
		b = b[n:]
	}
	return out
}

func (l *link) close() {
	_ = l.conn.CloseNow()
	if l.zip != nil && l.zip.dec != nil {
		l.zip.dec.Close()
	}
}

var errPacked = errors.New("fluxer: unreadable compressed gateway message")

// inflater unpacks what the server sends. All messages of a connection are one zstd stream, and each ends with a whole block.
type inflater struct {
	dec         *zstd.Decoder
	head, block []byte // what the decoder may read next
}

func (z *inflater) unpack(message []byte, out *buffer) error {
	if z.dec == nil {
		var h zstd.Header
		if err := h.Decode(message); err != nil {
			return errPacked
		}
		z.head, message = bytes.Clone(message[:h.HeaderSize]), message[h.HeaderSize:]
		dec, err := zstd.NewReader(z, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true), zstd.WithDecoderMaxWindow(8<<20))
		if err != nil {
			return err
		}
		z.dec = dec
	}
	for len(message) > 0 {
		if len(message) < 3 {
			return errPacked
		}
		h := int(message[0]) | int(message[1])<<8 | int(message[2])<<16
		size, end := h>>3, 3+h>>3
		if h>>1&3 == 1 { // one byte that repeats
			end = 4
		}
		if end > len(message) {
			return errPacked
		}
		if size > 0 { // after an empty block the decoder would wait for another one
			z.block = message[:end]
			out.Grow(maxBlock)
			n, err := z.dec.Read(out.AvailableBuffer()[:maxBlock])
			if err != nil {
				return errors.Join(errPacked, err)
			}
			_, _ = out.Write(out.AvailableBuffer()[:n])
			if out.Len() > readLimit {
				return errPacked
			}
		}
		message = message[end:]
	}
	return nil
}

// Read gives the decoder the header of the stream and then one block at a time.
func (z *inflater) Read(p []byte) (int, error) {
	from := &z.head
	if len(*from) == 0 {
		from = &z.block
	}
	if len(*from) == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	n := copy(p, *from)
	*from = (*from)[n:]
	return n, nil
}
