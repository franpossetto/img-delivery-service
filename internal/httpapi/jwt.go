package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var (
	errInvalidToken  = errors.New("invalid token")
	errExpiredToken  = errors.New("token expired")
	errInvalidIssuer = errors.New("invalid token issuer")
)

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ,omitempty"`
}

// JWTClaims represents the supported claims decoded from an HS256 Bearer JWT.
type JWTClaims struct {
	Sub        string `json:"sub,omitempty"`
	Iss        string `json:"iss,omitempty"`
	Exp        int64  `json:"exp,omitempty"`
	Nbf        int64  `json:"nbf,omitempty"`
	Preset     string `json:"preset,omitempty"`
	PathPrefix string `json:"path_prefix,omitempty"`
}

// VerifyHS256JWT verifies an HS256 JWT in memory using constant-time HMAC-SHA256 comparison.
func VerifyHS256JWT(token, secret, expectedIssuer string, now time.Time) (JWTClaims, error) {
	if secret == "" {
		return JWTClaims{}, errInvalidToken
	}

	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return JWTClaims{}, errInvalidToken
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return JWTClaims{}, errInvalidToken
	}
	var hdr jwtHeader
	if err := json.Unmarshal(headerBytes, &hdr); err != nil || hdr.Alg != "HS256" {
		return JWTClaims{}, errInvalidToken
	}

	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return JWTClaims{}, errInvalidToken
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(parts[0]))
	mac.Write([]byte{'.'})
	mac.Write([]byte(parts[1]))
	expectedSig := mac.Sum(nil)

	if subtle.ConstantTimeCompare(sigBytes, expectedSig) != 1 {
		return JWTClaims{}, errInvalidToken
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return JWTClaims{}, errInvalidToken
	}
	var claims JWTClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return JWTClaims{}, errInvalidToken
	}

	nowUnix := now.Unix()
	if claims.Exp <= 0 || nowUnix >= claims.Exp {
		return JWTClaims{}, errExpiredToken
	}
	if claims.Nbf > 0 && nowUnix < claims.Nbf {
		return JWTClaims{}, errInvalidToken
	}
	if expectedIssuer != "" && claims.Iss != expectedIssuer {
		return JWTClaims{}, errInvalidIssuer
	}

	return claims, nil
}
