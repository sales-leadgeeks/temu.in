package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Claims identify the caller of a request. Role and Verified come from the
// database on every request, not from the token, so changes apply at once.
type Claims struct {
	UserID    uint
	SessionID string
	Role      string
	Verified  bool
	// NeedsTwoFactor: an administrator who acts as an ordinary user until they
	// have set up a second factor.
	NeedsTwoFactor bool
}

const tokenIssuer = "temu.in"

type accessClaims struct {
	SessionID string `json:"sid"`
	jwt.RegisteredClaims
}

func signAccessToken(secret []byte, userID uint, sessionID string, now time.Time, ttl time.Duration) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims{SessionID: sessionID, RegisteredClaims: jwt.RegisteredClaims{
		Issuer: tokenIssuer, Subject: strconv.FormatUint(uint64(userID), 10), IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
	}}).SignedString(secret)
}

func parseAccessToken(secret []byte, raw string, now func() time.Time) (userID uint, sessionID string, err error) {
	var claims accessClaims
	_, err = jwt.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) { return secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer(tokenIssuer), jwt.WithExpirationRequired(), jwt.WithTimeFunc(now))
	if err != nil {
		return 0, "", err
	}
	id, err := strconv.ParseUint(claims.Subject, 10, 32)
	if err != nil || id == 0 || claims.SessionID == "" {
		return 0, "", errors.New("access token has no user or session")
	}
	return uint(id), claims.SessionID, nil
}

// NewSecret returns a random token and the hash to store for it.
func NewSecret() (raw, hash string, err error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", fmt.Errorf("generate token: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(b[:])
	return raw, HashSecret(raw), nil
}

// challenge is what PKCE shows of a verifier (RFC 7636, S256).
func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// HashSecret is how a random token is stored and looked up.
func HashSecret(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
