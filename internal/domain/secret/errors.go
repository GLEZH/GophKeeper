package secret

import "errors"

var (
	// ErrInvalidName reports a secret without a name
	ErrInvalidName = errors.New("secret name is empty")
	// ErrInvalidKind reports an unknown secret kind
	ErrInvalidKind = errors.New("invalid secret kind")
	// ErrEmptyData reports a secret without data
	ErrEmptyData = errors.New("secret data is empty")
	// ErrInvalidCardNumber reports a card number that fails the Luhn check
	ErrInvalidCardNumber = errors.New("invalid card number")
	// ErrInvalidCardExpiry reports a card expiry date that is not MM/YY
	ErrInvalidCardExpiry = errors.New("invalid card expiry date")
	// ErrInvalidCardCode reports a card security code that is not 3 or 4 digits
	ErrInvalidCardCode = errors.New("invalid card security code")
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
