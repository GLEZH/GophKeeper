package security

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/GLEZH/GophKeeper/internal/domain/user"
	"github.com/golang-jwt/jwt/v4"
)

const (
	tokenTTL = 24 * time.Hour
	// MinSecretLength is the shortest signing secret in bytes, HS256 needs a key of at least 256 bits
	MinSecretLength = 32
	// minSecretSymbols rejects long secrets made of a few repeated characters
	minSecretSymbols = 8
)

// ErrWeakSecret reports a signing secret that is too short or too simple
var ErrWeakSecret = fmt.Errorf("authentication secret must be at least %d random bytes", MinSecretLength)

// TokenManager issues and verifies signed access tokens
type TokenManager struct {
	secret []byte
	now    func() time.Time
}

// NewTokenManager creates a token manager with an HMAC secret
//
// A secret shorter than MinSecretLength or made of a few repeated characters is rejected
func NewTokenManager(secret string) (*TokenManager, error) {
	if err := CheckSecret(secret); err != nil {
		return nil, err
	}
	return &TokenManager{secret: []byte(secret), now: time.Now}, nil
}

// CheckSecret reports ErrWeakSecret for a secret that is unsafe for signing tokens
func CheckSecret(secret string) error {
	if len(secret) < MinSecretLength {
		return ErrWeakSecret
	}
	symbols := map[byte]struct{}{}
	for i := 0; i < len(secret); i++ {
		symbols[secret[i]] = struct{}{}
	}
	if len(symbols) < minSecretSymbols {
		return ErrWeakSecret
	}
	return nil
}

// Issue signs a token for a user
func (m *TokenManager) Issue(userID user.ID) (string, error) {
	now := m.now()
	claims := jwt.RegisteredClaims{
		Subject:   strconv.FormatInt(int64(userID), 10),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(tokenTTL)),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(m.secret)
}

// Verify checks a token and returns the ID of its user
func (m *TokenManager) Verify(value string) (user.ID, error) {
	claims := &jwt.RegisteredClaims{}
	token, err := jwt.ParseWithClaims(value, claims, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %s", token.Method.Alg())
		}
		return m.secret, nil
	})
	if err != nil {
		return 0, err
	}
	if !token.Valid || claims.Subject == "" {
		return 0, errors.New("invalid token")
	}
	valueID, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil || valueID <= 0 {
		return 0, errors.New("invalid token subject")
	}
	return user.ID(valueID), nil
}
