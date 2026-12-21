package user

import (
	"errors"
	"fmt"
)

var (
	// ErrInvalidCredentials reports a wrong login or password
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrLoginTaken reports a login that belongs to another user
	ErrLoginTaken = errors.New("login already taken")
	// ErrInvalidInput reports an empty login or password or a password longer than MaxPasswordLength
	ErrInvalidInput = errors.New("invalid user input")
	// ErrLoginTooLong reports a login longer than MaxLoginLength
	ErrLoginTooLong = fmt.Errorf("login is longer than %d characters", MaxLoginLength)
	// ErrNotFound reports a missing user
	ErrNotFound = errors.New("user not found")
	// ErrUnauthenticated reports a missing, invalid or expired access token
	ErrUnauthenticated = errors.New("authentication required")
)
