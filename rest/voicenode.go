package rest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"time"
)

// VoiceJoin authenticates a new voice server with a join token
// (PreviewVoiceJoin, CreateVoiceJoin).
func VoiceJoin(token string) Auth { return Auth{header: "VoiceJoin " + token} }

// VoiceNode authenticates a voice server with its LiveKit key, for GetVoiceNode,
// UpdateVoiceNode and DeleteVoiceNode. Every request is signed individually.
func VoiceNode(apiKey, apiSecret string) Auth {
	return Auth{sign: func(method, route string, body []byte) string {
		claims := struct {
			Issuer   string `json:"iss"`
			Audience string `json:"aud"`
			Method   string `json:"method"`
			Path     string `json:"path"`
			SHA256   string `json:"sha256"`
			Expires  int64  `json:"exp"`
		}{apiKey, "fluxer-voice-node", method, route, "", time.Now().Add(time.Minute).Unix()}
		if len(body) > 0 {
			sum := sha256.Sum256(body)
			claims.SHA256 = base64.StdEncoding.EncodeToString(sum[:])
		}
		payload, _ := json.Marshal(claims) // only strings and one number
		enc := base64.RawURLEncoding
		msg := enc.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + enc.EncodeToString(payload)
		h := hmac.New(sha256.New, []byte(apiSecret))
		h.Write([]byte(msg))
		return "Bearer " + msg + "." + enc.EncodeToString(h.Sum(nil))
	}}
}
