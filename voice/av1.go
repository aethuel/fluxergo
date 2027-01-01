package voice

import (
	"crypto/cipher"
	"crypto/rand"
	"errors"

	"github.com/livekit/server-sdk-go/v2/e2ee"
)

// Only the contents of the OBUs are encrypted. Checksum and IV are in a metadata OBU
// at the end: 0x2A 0x20 'L' 'K' 1 <key index> <IV 12> <checksum 16>
const av1TrailLen = 34

var errAV1 = errors.New("voice: corrupt AV1 picture")

const (
	obuDelimiter = 2
	obuHeader    = 3
	obuFrame     = 6
	obuTileList  = 8
	obuPadding   = 15
)

func obus(p []byte, fn func(kind byte, header, body []byte)) error {
	for len(p) > 0 {
		h := p[0]
		if h&0x81 != 0 {
			return errAV1
		}
		n := 1 + int(h>>2&1)
		if len(p) < n {
			return errAV1
		}
		size, used := uint64(len(p)-n), 0 // int could overflow with 32 bit
		if h&2 != 0 {
			size = 0
			for shift := 0; ; shift += 7 {
				if n+used >= len(p) || shift > 28 {
					return errAV1
				}
				b := p[n+used]
				used++
				size |= uint64(b&0x7f) << shift
				if b&0x80 == 0 {
					break
				}
			}
		}
		if size > uint64(len(p)-n-used) {
			return errAV1
		}
		end := n + used + int(size)
		fn(h>>3&15, p[:n], p[n+used:end])
		p = p[end:]
	}
	return nil
}

// Brings a picture into the form it has after transport. Only then do the authenticated
// headers match on both sides.
func normalAV1(p []byte) ([]byte, error) {
	out := make([]byte, 0, len(p)+16)
	err := obus(p, func(kind byte, header, body []byte) {
		if kind == obuDelimiter || kind == obuTileList || kind == obuPadding {
			return
		}
		out = append(out, header[0]|2)
		out = append(out, header[1:]...)
		n := len(body)
		for ; n > 0x7f; n >>= 7 {
			out = append(out, byte(n)|0x80)
		}
		out = append(append(out, byte(n)), body...)
	})
	return out, err
}

// In frame OBUs the first content byte stays in the clear too.
func secretAV1(p []byte) (secret [][]byte, open []byte, total int, err error) {
	start := 0
	err = obus(p, func(kind byte, _, body []byte) {
		if len(body) > 0 && (kind == obuHeader || kind == obuFrame) {
			body = body[1:]
		}
		// body is a slice of p: its position follows from the capacity behind it.
		at := cap(p) - cap(body)
		open = append(open, p[start:at]...)
		start = at + len(body)
		secret = append(secret, body)
		total += len(body)
	})
	return secret, open, total, err
}

type av1Encryptor struct{ keys *e2ee.ExternalKeyProvider }

func (e av1Encryptor) gcm(kid uint32) (cipher.AEAD, error) {
	key, err := e.keys.GetKey(kid)
	if err != nil {
		return nil, err
	}
	return newGCM(key)
}

func (e av1Encryptor) EncryptFrame(p []byte) ([]byte, error) {
	kid := e.keys.CurrentKeyIndex()
	gcm, err := e.gcm(kid)
	if err != nil {
		return nil, err
	}
	out, err := normalAV1(p)
	if err != nil || len(out) == 0 {
		return nil, err
	}
	secret, open, total, err := secretAV1(out)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, 0, total+tagLen)
	for _, s := range secret {
		plain = append(plain, s...)
	}
	var iv [ivLen]byte
	if _, err := rand.Read(iv[:]); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(plain[:0], iv[:], plain, open)
	rest := sealed
	for _, s := range secret {
		rest = rest[copy(s, rest):]
	}
	out = append(out, 0x2a, 32, 'L', 'K', 1, byte(kid))
	return append(append(out, iv[:]...), sealed[total:]...), nil
}

func (e av1Encryptor) DecryptFrame(p []byte) ([]byte, error) {
	n := len(p) - av1TrailLen
	if n <= 0 || string(p[n:n+5]) != "\x2a\x20LK\x01" {
		return nil, errFrame
	}
	gcm, err := e.gcm(uint32(p[n+5]))
	if err != nil {
		return nil, err
	}
	out := append(make([]byte, 0, n), p[:n]...)
	secret, open, total, err := secretAV1(out)
	if err != nil {
		return nil, err
	}
	sealed := make([]byte, 0, total+tagLen)
	for _, s := range secret {
		sealed = append(sealed, s...)
	}
	sealed = append(sealed, p[n+18:]...)
	plain, err := gcm.Open(sealed[:0], p[n+6:n+18], sealed, open)
	if err != nil {
		return nil, err
	}
	for _, s := range secret {
		plain = plain[copy(s, plain):]
	}
	return out, nil
}
