package voice

import (
	"crypto/aes"
	"crypto/cipher"
	crand "crypto/rand"
	"errors"
	"math/rand/v2"

	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs/vp9"
)

// The usual packetizer reads the picture's header, which is encrypted here.
// Key frame flag and size are therefore taken from the clear picture beforehand.
type vp9Sealed struct {
	picture uint16
	header  vp9.Header
}

func newVP9Sealed() *vp9Sealed { return &vp9Sealed{picture: uint16(rand.Uint32()) & 0x7fff} }

func (v *vp9Sealed) prepare(plain []byte) error {
	v.header = vp9.Header{}
	if err := v.header.Unmarshal(plain); err != nil {
		return errors.Join(ErrNotVideo, err)
	}
	return nil
}

// RFC 9628, without flexible mode
func (v *vp9Sealed) Payload(mtu uint16, sealed []byte) (out [][]byte) {
	key := !v.header.NonKeyFrame
	for first := true; len(sealed) > 0; first = false {
		head := []byte{0x80 | 0x01, byte(v.picture>>8) | 0x80, byte(v.picture)} // picture ID present
		if first {
			head[0] |= 0x08 // start
		}
		if !key {
			head[0] |= 0x40 // depends on earlier pictures
		} else if first {
			w, h := v.header.Width(), v.header.Height()
			head[0] |= 0x02 // stream description: one layer, size, one picture per group
			head = append(head, 0x18, byte(w>>8), byte(w), byte(h>>8), byte(h), 1, 0x14, 1)
		}
		n := min(int(mtu)-len(head), len(sealed))
		if n == len(sealed) {
			head[0] |= 0x04 // end
		}
		out = append(out, append(head, sealed[:n]...))
		sealed = sealed[n:]
	}
	v.picture = (v.picture + 1) & 0x7fff
	return out
}

var _ rtp.Payloader = (*vp9Sealed)(nil)

// LiveKit detects key frames by the first byte and stops forwarding if it makes no sense.
// The random IV is therefore chosen so that this byte is the same in the clear and encrypted
// (256 attempts on average). This only reveals what the packet header states openly anyway.
func sealVP9(p []byte, kid uint8, block cipher.Block) ([]byte, error) {
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// GCM encrypts the first block with AES(IV | counter 2).
	var counter, stream [aes.BlockSize]byte
	counter[15] = 2
	for {
		if _, err := crand.Read(counter[:ivLen]); err != nil {
			return nil, err
		}
		if block.Encrypt(stream[:], counter[:]); stream[0] == 0 {
			break
		}
	}
	iv := counter[:ivLen]
	out := gcm.Seal(make([]byte, 0, len(p)+tagLen+ivLen+trailLen), iv, p, nil)
	return append(append(out, iv...), ivLen, kid), nil
}
