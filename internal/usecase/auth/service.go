// Package auth registers users and checks their credentials
package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/GLEZH/GophKeeper/internal/domain/user"
)

// Credentials is a login and password pair sent by a client
//
// The password is the authentication key derived from the master password on the client
type Credentials struct {
	Login    string
	Password string
}

// Service registers users and issues access tokens
type Service struct {
	users  userStore
	hasher passwordHasher
	tokens tokenIssuer
}

// NewService creates an authentication service
func NewService(users userStore, hasher passwordHasher, tokens tokenIssuer) *Service {
	return &Service{users: users, hasher: hasher, tokens: tokens}
}

// Register creates a user and returns an access token
func (s *Service) Register(ctx context.Context, credentials Credentials) (string, error) {
	credentials.Login = strings.TrimSpace(credentials.Login)
	if credentials.Login == "" || credentials.Password == "" {
		return "", user.ErrInvalidInput
	}

	hash, err := s.hasher.Hash(credentials.Password)
	if err != nil {
		return "", err
	}
	registered, err := s.users.CreateUser(ctx, credentials.Login, hash)
	if err != nil {
		return "", err
	}
	return s.tokens.Issue(registered.ID)
}

// Login checks credentials and returns an access token
func (s *Service) Login(ctx context.Context, credentials Credentials) (string, error) {
	credentials.Login = strings.TrimSpace(credentials.Login)
	if credentials.Login == "" || credentials.Password == "" {
		return "", user.ErrInvalidInput
	}

	registered, err := s.users.FindByLogin(ctx, credentials.Login)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			return "", user.ErrInvalidCredentials
		}
		return "", err
	}
	if err = s.hasher.Compare(registered.PasswordHash, credentials.Password); err != nil {
		return "", user.ErrInvalidCredentials
	}
	return s.tokens.Issue(registered.ID)
}
