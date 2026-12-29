package rest

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	captchaTries    = 2           // solutions for one request
	captchaCost     = 2_000_000   // rounds per attempt. Fluxer allows 20,000, and 64 times as many after heavy use
	captchaAttempts = 100_000     // Fluxer allows 20,000
	captchaTime     = time.Minute // like Fluxer's own app
)

var errCaptcha = errors.New("fluxer: the server asks for a captcha that is unknown or too much work")

// One at a time in the whole program, so that many requests do not take all CPU cores.
var solving = make(chan struct{}, 1)

type captcha struct {
	Parameters Raw    `json:"parameters"` // signed, so it goes back as it came
	Signature  string `json:"signature"`
}

type captchaSolution struct {
	Counter    uint32 `json:"counter"`
	DerivedKey string `json:"derivedKey"`
}

// captchaOf returns the challenge of an answer, or nil.
func captchaOf(e *Error) Raw {
	if e.Status != http.StatusBadRequest || e.Code != CodeCaptchaRequired && e.Code != CodeInvalidCaptcha {
		return nil
	}
	return e.Extra["altcha_challenge"]
}

// solve does the work and keeps the proof for the next attempt.
func (x *exchange) solve(ctx context.Context, challenge Raw) error {
	start := time.Now()
	token, err := solveCaptcha(ctx, challenge)
	if err != nil {
		return err
	}
	x.captcha = token
	report(x.client, Events.Debug, fmt.Sprintf("%s %s: captcha solved in %s", x.op.Method, masked(x.path, x.op.Route), time.Since(start).Round(time.Millisecond)))
	return nil
}

func solveCaptcha(ctx context.Context, challenge Raw) (token string, err error) {
	var c captcha
	var p struct {
		Algorithm string `json:"algorithm"`
		Nonce     string `json:"nonce"`
		Salt      string `json:"salt"`
		Prefix    string `json:"keyPrefix"`
		Cost      int    `json:"cost"`
		KeyLength int    `json:"keyLength"`
	}
	if json.Unmarshal(challenge, &c) != nil || json.Unmarshal(c.Parameters, &p) != nil {
		return "", errCaptcha
	}
	nonce, err1 := hex.DecodeString(p.Nonce)
	salt, err2 := hex.DecodeString(p.Salt)
	if err1 != nil || err2 != nil || p.Algorithm != "PBKDF2/SHA-256" || p.Cost < 1 || p.Cost > captchaCost ||
		p.KeyLength < 1 || p.KeyLength > sha256.Size || len(p.Prefix) > 2*p.KeyLength {
		return "", errCaptcha
	}
	select {
	case solving <- struct{}{}:
		defer func() { <-solving }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	s, err := search(ctx, nonce, salt, p.Cost, p.KeyLength, strings.ToLower(p.Prefix))
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(struct {
		Challenge captcha          `json:"challenge"`
		Solution  *captchaSolution `json:"solution"`
	}{c, s})
	return base64.StdEncoding.EncodeToString(data), err
}

// search tries one number after another until the key begins as asked.
func search(ctx context.Context, nonce, salt []byte, cost, length int, prefix string) (*captchaSolution, error) {
	work, stop := context.WithTimeout(ctx, captchaTime)
	defer stop()
	var next atomic.Uint32
	var found atomic.Pointer[captchaSolution]
	var workers sync.WaitGroup
	for range min(max(runtime.GOMAXPROCS(0)/2, 1), 8) { // the rest is for the bot
		workers.Go(func() {
			password := append(append([]byte(nil), nonce...), 0, 0, 0, 0)
			for {
				n := next.Add(1) - 1
				if n >= captchaAttempts {
					return
				}
				binary.BigEndian.PutUint32(password[len(nonce):], n)
				key, ok := deriveKey(work, password, salt, cost)
				if !ok {
					return
				}
				if text := hex.EncodeToString(key[:length]); strings.HasPrefix(text, prefix) {
					found.Store(&captchaSolution{n, text})
					stop()
					return
				}
			}
		})
	}
	workers.Wait()
	if s := found.Load(); s != nil {
		return s, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, errCaptcha
}

// deriveKey is the first block of PBKDF2 with SHA-256. Unlike crypto/pbkdf2, it stops when ctx ends.
func deriveKey(ctx context.Context, password, salt []byte, cost int) (key [sha256.Size]byte, ok bool) {
	h := hmac.New(sha256.New, password)
	h.Write(salt)
	h.Write([]byte{0, 0, 0, 1})
	var u [sha256.Size]byte
	h.Sum(u[:0])
	key = u
	for i := 1; i < cost; i++ {
		if i%1024 == 0 && ctx.Err() != nil {
			return key, false
		}
		h.Reset()
		h.Write(u[:])
		h.Sum(u[:0])
		for j := range key {
			key[j] ^= u[j]
		}
	}
	return key, ctx.Err() == nil
}
