package voice

import (
	"bytes"
	"crypto/cipher"

	"github.com/livekit/server-sdk-go/v2/e2ee"
)

// Own code, because for H.265 the LiveKit SDK does not match the web client and silently returns
// blocks without a picture unencrypted. Here that is an error.

// Length of the clear part, or -1 if there is no picture.
func nalClear(p []byte, codec Codec) int {
	for at := 0; ; {
		i := bytes.Index(p[at:], []byte{0, 0, 1})
		if i < 0 || at+i+3 >= len(p) {
			return -1
		}
		at += i + 3
		if codec == H265 {
			if p[at]>>1&0x3f < 32 {
				return min(at+3, len(p))
			}
		} else if kind := p[at] & 0x1f; kind == 1 || kind == 5 {
			return min(at+2, len(p))
		}
	}
}

func nalSealer(codec Codec) e2ee.EncryptFunc {
	return func(p []byte, kid uint8, block cipher.Block) ([]byte, error) {
		n := nalClear(p, codec)
		if n < 0 {
			return nil, ErrNotVideo
		}
		sealed, err := sealer(func([]byte) int { return n })(p, kid, block)
		if err != nil {
			return nil, err
		}
		return escape(sealed, n), nil
	}
}

func nalOpener(codec Codec) e2ee.DecryptFunc {
	return func(p, _ []byte, block cipher.Block) ([]byte, error) {
		n := nalClear(p, codec)
		if n < 0 {
			return nil, errFrame
		}
		p = unescape(p, n)
		if len(p) < n+tagLen+ivLen+trailLen {
			return nil, errFrame
		}
		return opener(func([]byte) int { return n })(p, nil, block)
	}
}

// From n on, inserts a 3 after two zeros where a start code would otherwise appear.
func escape(p []byte, n int) []byte {
	out := append(make([]byte, 0, len(p)+len(p)/64+8), p[:n]...)
	zeros := 0
	for _, b := range p[n:] {
		if b <= 3 && zeros >= 2 {
			out, zeros = append(out, 3), 0
		}
		out = append(out, b)
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

func unescape(p []byte, n int) []byte {
	out := append(make([]byte, 0, len(p)), p[:n]...)
	zeros := 0
	for _, b := range p[n:] {
		if b == 3 && zeros >= 2 {
			zeros = 0
			continue
		}
		out = append(out, b)
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}
