package voice

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/livekit/server-sdk-go/v2/e2ee"
	"github.com/livekit/server-sdk-go/v2/e2ee/types"
	"github.com/pion/webrtc/v4"
)

// LiveKit format (AES-128-GCM), for AV1 see av1.go:
// header (clear) | content+checksum | IV (12) | IV length | key index
const (
	ivLen    = 12
	tagLen   = 16
	trailLen = 2
)

var errFrame = errors.New("voice: corrupt encrypted frame")

type crypt struct {
	keys *e2ee.ExternalKeyProvider
}

func newCrypt(key string) (*crypt, error) {
	k := e2ee.NewExternalKeyProvider()
	if err := k.SetKeyFromPassphrase(key, 0); err != nil {
		return nil, fmt.Errorf("voice: key: %w", err)
	}
	return &crypt{k}, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (c *crypt) encryptor(mime string) (types.FrameEncryptor, error) {
	switch strings.ToLower(mime) {
	case strings.ToLower(webrtc.MimeTypeOpus):
		return lksdk.NewFrameEncryptor(c.keys, lksdk.CodecOpus)
	case strings.ToLower(webrtc.MimeTypeH264):
		return e2ee.NewGCMFrameEncryptor(c.keys, nalSealer(H264))
	case strings.ToLower(webrtc.MimeTypeH265):
		return e2ee.NewGCMFrameEncryptor(c.keys, nalSealer(H265))
	case strings.ToLower(webrtc.MimeTypeVP8):
		return e2ee.NewGCMFrameEncryptor(c.keys, sealer(vp8Clear))
	case strings.ToLower(webrtc.MimeTypeVP9):
		return e2ee.NewGCMFrameEncryptor(c.keys, sealVP9)
	case strings.ToLower(webrtc.MimeTypeAV1):
		return av1Encryptor{c.keys}, nil
	}
	return nil, fmt.Errorf("voice: %s cannot be sent encrypted", mime)
}

// nil: format is not supported.
func (c *crypt) decryptor(mime string, sif []byte) types.FrameDecryptor {
	var fn e2ee.DecryptFunc
	switch strings.ToLower(mime) {
	case strings.ToLower(webrtc.MimeTypeOpus):
		fn = lksdk.DecryptGCMAudioSampleCustomCipher
	case strings.ToLower(webrtc.MimeTypeH264):
		fn = nalOpener(H264)
	case strings.ToLower(webrtc.MimeTypeH265):
		fn = nalOpener(H265)
	case strings.ToLower(webrtc.MimeTypeVP8):
		fn = opener(vp8Clear)
	case strings.ToLower(webrtc.MimeTypeVP9):
		fn = opener(vp9Clear)
	case strings.ToLower(webrtc.MimeTypeAV1):
		return guard{av1Encryptor{c.keys}}
	default:
		return nil
	}
	return guard{e2ee.NewGCMFrameDecryptor(c.keys, checked(fn), sif)}
}

// The SDK computes negative lengths for frames that are too short; otherwise a stranger could
// crash the bot with a tiny packet.
func checked(fn e2ee.DecryptFunc) e2ee.DecryptFunc {
	return func(p, sif []byte, b cipher.Block) ([]byte, error) {
		if len(p) < 1+tagLen+ivLen+trailLen || p[len(p)-2] != ivLen {
			return nil, errFrame
		}
		return fn(p, sif, b)
	}
}

type guard struct{ d types.FrameDecryptor }

func (g guard) DecryptFrame(p []byte) (out []byte, err error) {
	defer func() {
		if recover() != nil { // SDK errors on deliberately corrupt frames
			out, err = nil, errFrame
		}
	}()
	return g.d.DecryptFrame(p)
}

// The lowest bit separates key frames (0) from delta frames (1).
func vp8Clear(p []byte) int {
	n := 3
	if len(p) > 0 && p[0]&1 == 0 {
		n = 10
	}
	return min(n, len(p))
}

func vp9Clear([]byte) int { return 0 }

func sealer(clear func([]byte) int) e2ee.EncryptFunc {
	return func(p []byte, kid uint8, block cipher.Block) ([]byte, error) {
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		n := clear(p)
		out := make([]byte, n, len(p)+tagLen+ivLen+trailLen)
		copy(out, p)
		var iv [ivLen]byte
		if _, err := rand.Read(iv[:]); err != nil {
			return nil, err
		}
		out = gcm.Seal(out, iv[:], p[n:], p[:n])
		out = append(out, iv[:]...)
		return append(out, ivLen, kid), nil
	}
}

func opener(clear func([]byte) int) e2ee.DecryptFunc {
	return func(p, _ []byte, block cipher.Block) ([]byte, error) {
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		end := len(p) - trailLen - ivLen
		n := min(clear(p), end-tagLen)
		return gcm.Open(append(make([]byte, 0, end), p[:n]...), p[end:end+ivLen], p[n:end], p[:n])
	}
}
