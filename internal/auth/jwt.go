package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Claims are the JWT payload. typ separates access from refresh tokens so a
// refresh token cannot be used as an access token and vice versa.
type Claims struct {
	Sub string `json:"sub"`
	Typ string `json:"typ"`
	Exp int64  `json:"exp"`
	Iat int64  `json:"iat"`
}

const (
	tokenAccess  = "access"
	tokenRefresh = "refresh"
)

var (
	// ErrInvalidToken is returned for any parse, signature or expiry failure.
	ErrInvalidToken = errors.New("invalid token")
)

// signJWT produces an HS256 JWT over the raw JSON claims. The secret is the
// application's JWT_SECRET.
func signJWT(claims Claims, secret string) (string, error) {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	body := header + "." + base64.RawURLEncoding.EncodeToString(payload)
	sig := hmacSHA256(body, secret)
	return body + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// parseJWT verifies the signature and expiry and returns the claims.
func parseJWT(token, secret string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, ErrInvalidToken
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	expected := hmacSHA256(parts[0]+"."+parts[1], secret)
	if !hmac.Equal(sig, expected) {
		return Claims{}, ErrInvalidToken
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	var claims Claims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return Claims{}, ErrInvalidToken
	}
	if claims.Exp == 0 || time.Now().Unix() >= claims.Exp {
		return Claims{}, ErrInvalidToken
	}
	return claims, nil
}

func hmacSHA256(message, secret string) []byte {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(message))
	return m.Sum(nil)
}

// hashToken returns the hex SHA-256 of a token, for storing only a hash at rest.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return fmt.Sprintf("%x", sum)
}
