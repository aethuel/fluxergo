package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"
)

// TOTP is for Credentials.Code if nobody is there to type one. The secret is the text Fluxer shows when the second factor is set up.
// Each code works only once, so a second sign-in waits for the next one, up to 30 seconds.
func TOTP(secret string) func(ctx context.Context) (string, error) {
	return func(context.Context) (string, error) { return totp(secret, time.Now()) }
}

// RFC 6238, with what all apps use: SHA-1, 30 seconds, 6 digits.
func totp(secret string, at time.Time) (string, error) {
	secret = strings.ToUpper(strings.TrimRight(strings.Join(strings.Fields(secret), ""), "="))
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil || len(key) == 0 { // the reason would show parts of the secret
		return "", errors.New("fluxer: the secret for the second factor is not valid")
	}
	h := hmac.New(sha1.New, key)
	_ = binary.Write(h, binary.BigEndian, at.Unix()/30)
	sum := h.Sum(nil)
	n := binary.BigEndian.Uint32(sum[sum[len(sum)-1]&15:]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000), nil
}
