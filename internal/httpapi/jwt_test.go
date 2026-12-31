package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func signTestJWT(t *testing.T, alg string, claims JWTClaims, secret string) string {
	t.Helper()
	hdrJSON, err := json.Marshal(jwtHeader{Alg: alg, Typ: "JWT"})
	if err != nil {
		t.Fatalf("marshal header: %v", err)
	}
	payloadJSON, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}
	hdrB64 := base64.RawURLEncoding.EncodeToString(hdrJSON)
	payloadB64 := base64.RawURLEncoding.EncodeToString(payloadJSON)
	signingInput := hdrB64 + "." + payloadB64

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signingInput))
	sigB64 := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + sigB64
}

func TestVerifyHS256JWT(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	secret := "test-super-secret-signing-key-32chars"

	tests := []struct {
		name           string
		token          string
		secret         string
		expectedIssuer string
		wantErr        error
		wantSub        string
	}{
		{
			name: "valid token with claims",
			token: signTestJWT(t, "HS256", JWTClaims{
				Sub:        "user-123",
				Iss:        "https://proj.supabase.co/auth/v1",
				Exp:        now.Add(5 * time.Minute).Unix(),
				Preset:     "avatar",
				PathPrefix: "users/123",
			}, secret),
			secret:         secret,
			expectedIssuer: "https://proj.supabase.co/auth/v1",
			wantSub:        "user-123",
		},
		{
			name: "wrong signing secret",
			token: signTestJWT(t, "HS256", JWTClaims{
				Sub: "user-123",
				Exp: now.Add(5 * time.Minute).Unix(),
			}, "other-secret"),
			secret:  secret,
			wantErr: errInvalidToken,
		},
		{
			name: "expired token",
			token: signTestJWT(t, "HS256", JWTClaims{
				Sub: "user-123",
				Exp: now.Add(-1 * time.Second).Unix(),
			}, secret),
			secret:  secret,
			wantErr: errExpiredToken,
		},
		{
			name: "token not valid before nbf",
			token: signTestJWT(t, "HS256", JWTClaims{
				Sub: "user-123",
				Nbf: now.Add(1 * time.Minute).Unix(),
				Exp: now.Add(5 * time.Minute).Unix(),
			}, secret),
			secret:  secret,
			wantErr: errInvalidToken,
		},
		{
			name: "issuer mismatch",
			token: signTestJWT(t, "HS256", JWTClaims{
				Sub: "user-123",
				Iss: "https://other.supabase.co/auth/v1",
				Exp: now.Add(5 * time.Minute).Unix(),
			}, secret),
			secret:         secret,
			expectedIssuer: "https://proj.supabase.co/auth/v1",
			wantErr:        errInvalidIssuer,
		},
		{
			name: "non-HS256 algorithm rejected",
			token: signTestJWT(t, "none", JWTClaims{
				Sub: "user-123",
				Exp: now.Add(5 * time.Minute).Unix(),
			}, secret),
			secret:  secret,
			wantErr: errInvalidToken,
		},
		{
			name:    "malformed token",
			token:   "not-a-jwt",
			secret:  secret,
			wantErr: errInvalidToken,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			claims, err := VerifyHS256JWT(tc.token, tc.secret, tc.expectedIssuer, now)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if claims.Sub != tc.wantSub {
				t.Fatalf("sub = %q, want %q", claims.Sub, tc.wantSub)
			}
		})
	}
}
