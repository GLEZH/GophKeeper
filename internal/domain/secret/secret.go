// Package secret describes the private data kept in a vault
package secret

import "strings"

// Kind tells which data a secret holds
type Kind string

const (
	// KindCredentials marks a login and password pair
	KindCredentials Kind = "login"
	// KindText marks arbitrary text
	KindText Kind = "text"
	// KindBinary marks arbitrary binary data
	KindBinary Kind = "binary"
	// KindCard marks bank card data
	KindCard Kind = "card"
)

// ParseKind validates a secret kind
func ParseKind(value string) (Kind, error) {
	switch kind := Kind(value); kind {
	case KindCredentials, KindText, KindBinary, KindCard:
		return kind, nil
	default:
		return "", ErrInvalidKind
	}
}

// Credentials is a login and password pair
type Credentials struct {
	Login    string
	Password string
}

// Binary is arbitrary binary data with the name of its source file
type Binary struct {
	Filename string
	Content  []byte
}

// Secret is one item of private data with free-form metadata
//
// Only the field that matches Kind is used
type Secret struct {
	Name        string
	Metadata    string
	Kind        Kind
	Credentials Credentials
	Text        string
	Binary      Binary
	Card        Card
}

// Validate checks that the secret has a name and data of its kind
func (s Secret) Validate() error {
	if strings.TrimSpace(s.Name) == "" {
		return ErrInvalidName
	}
	switch s.Kind {
	case KindCredentials:
		if s.Credentials.Login == "" && s.Credentials.Password == "" {
			return ErrEmptyData
		}
	case KindText:
		if s.Text == "" {
			return ErrEmptyData
		}
	case KindBinary:
		if len(s.Binary.Content) == 0 {
			return ErrEmptyData
		}
	case KindCard:
		return s.Card.Validate()
	default:
		return ErrInvalidKind
	}
	return nil
}
