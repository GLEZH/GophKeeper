package security

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/GLEZH/GophKeeper/internal/domain/user"
	"github.com/golang-jwt/jwt/v4"
	"golang.org/x/crypto/bcrypt"
)

func TestPasswordHasher(t *testing.T) {
	hasher := NewPasswordHasher(bcrypt.MinCost)
	hash, err := hasher.Hash("password")
	if err != nil || hash == "" || hash == "password" {
		t.Fatalf("Hash() = %q, %v", hash, err)
	}
	if err = hasher.Compare(hash, "password"); err != nil {
		t.Fatalf("Compare() error = %v", err)
	}
	if err = hasher.Compare(hash, "wrong"); err == nil {
		t.Fatal("Compare() error = nil")
	}
	if _, err = hasher.Hash(strings.Repeat("p", 73)); err == nil {
		t.Fatal("Hash() of a long password error = nil")
	}
	if NewPasswordHasher(0).cost != bcrypt.DefaultCost {
		t.Fatal("default cost is not used")
	}
}

const (
	testSecret  = "kq3V9xZp2LmR7tYw4NbC8dFh6JsG1aEu"
	otherSecret = "Zx8Cv7Bn6Mq5Wl4Ek3Rt2Yu1Io0PaSdF"
)

func newManager(t *testing.T, secret string) *TokenManager {
	t.Helper()
	manager, err := NewTokenManager(secret)
	if err != nil {
		t.Fatalf("NewTokenManager() error = %v", err)
	}
	return manager
}

func TestNewTokenManagerRejectsWeakSecrets(t *testing.T) {
	for _, secret := range []string{"", "secret", testSecret[:MinSecretLength-1], strings.Repeat("ab", MinSecretLength)} {
		if _, err := NewTokenManager(secret); !errors.Is(err, ErrWeakSecret) {
			t.Fatalf("NewTokenManager(%q) error = %v, want %v", secret, err, ErrWeakSecret)
		}
	}
}

func TestTokenManager(t *testing.T) {
	manager := newManager(t, testSecret)
	token, err := manager.Issue(42)
	if err != nil || token == "" {
		t.Fatalf("Issue() = %q, %v", token, err)
	}
	userID, err := manager.Verify(token)
	if err != nil || userID != 42 {
		t.Fatalf("Verify() = %d, %v", userID, err)
	}
	if _, err = manager.Verify("invalid"); err == nil {
		t.Fatal("Verify() of an invalid token error = nil")
	}
	if _, err = newManager(t, otherSecret).Verify(token); err == nil {
		t.Fatal("Verify() with another secret error = nil")
	}

	expired := newManager(t, testSecret)
	expired.now = func() time.Time { return time.Now().Add(-2 * tokenTTL) }
	token, err = expired.Issue(42)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = manager.Verify(token); err == nil {
		t.Fatal("Verify() of an expired token error = nil")
	}
}

func TestTokenManagerRejectsForeignTokens(t *testing.T) {
	manager := newManager(t, testSecret)
	tests := []struct {
		name   string
		method jwt.SigningMethod
		claims jwt.RegisteredClaims
	}{
		{name: "another algorithm", method: jwt.SigningMethodHS512, claims: jwt.RegisteredClaims{Subject: "42"}},
		{name: "empty subject", method: jwt.SigningMethodHS256},
		{name: "subject is not a number", method: jwt.SigningMethodHS256, claims: jwt.RegisteredClaims{Subject: "user"}},
		{name: "subject is not positive", method: jwt.SigningMethodHS256, claims: jwt.RegisteredClaims{Subject: "0"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			token, err := jwt.NewWithClaims(test.method, test.claims).SignedString([]byte(testSecret))
			if err != nil {
				t.Fatal(err)
			}
			if userID, err := manager.Verify(token); err == nil {
				t.Fatalf("Verify() = %d, error = nil", userID)
			}
		})
	}
	if _, err := manager.Issue(user.ID(1)); err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
}
