package vault

import "errors"

// Errors of the local vault, the validation errors of a secret are in the domain package secret
var (
	// ErrNotFound reports a missing secret
	ErrNotFound = errors.New("secret not found")
	// ErrAmbiguousName reports a name shared by several secrets
	ErrAmbiguousName = errors.New("several secrets have this name, use the id")
	// ErrInvalidPassword reports a wrong master password
	ErrInvalidPassword = errors.New("invalid master password")
	// ErrNotLoggedIn reports a vault that has no user yet
	ErrNotLoggedIn = errors.New("not logged in")
	// ErrUnsyncedChanges reports local changes that were not sent to the server
	ErrUnsyncedChanges = errors.New("vault has unsynced changes")
)
