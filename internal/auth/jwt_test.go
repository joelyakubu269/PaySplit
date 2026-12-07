package auth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJWT_RoundTrip(t *testing.T) {
	secret := "test-secret"
	tok, err := signJWT(Claims{Sub: "user-1", Typ: tokenAccess, Iat: time.Now().Unix(), Exp: time.Now().Add(time.Hour).Unix()}, secret)
	require.NoError(t, err)

	claims, err := parseJWT(tok, secret)
	require.NoError(t, err)
	assert.Equal(t, "user-1", claims.Sub)
	assert.Equal(t, tokenAccess, claims.Typ)
}

func TestJWT_WrongSecret(t *testing.T) {
	tok, err := signJWT(Claims{Sub: "u", Typ: tokenAccess, Exp: time.Now().Add(time.Hour).Unix()}, "secret-a")
	require.NoError(t, err)

	_, err = parseJWT(tok, "secret-b")
	assert.ErrorIs(t, err, ErrInvalidToken)
}

func TestJWT_Expired(t *testing.T) {
	tok, err := signJWT(Claims{Sub: "u", Typ: tokenAccess, Exp: time.Now().Add(-time.Minute).Unix()}, "secret")
	require.NoError(t, err)

	_, err = parseJWT(tok, "secret")
	assert.ErrorIs(t, err, ErrInvalidToken)
}

func TestJWT_Malformed(t *testing.T) {
	_, err := parseJWT("not-a-jwt", "secret")
	assert.ErrorIs(t, err, ErrInvalidToken)
}

func TestHashToken_Stable(t *testing.T) {
	assert.Equal(t, hashToken("abc"), hashToken("abc"))
	assert.NotEqual(t, hashToken("abc"), hashToken("abd"))
}
