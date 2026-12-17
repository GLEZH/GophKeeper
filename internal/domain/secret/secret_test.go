package secret

import (
	"errors"
	"testing"
)

func TestParseKind(t *testing.T) {
	for _, kind := range []Kind{KindCredentials, KindText, KindBinary, KindCard} {
		if got, err := ParseKind(string(kind)); err != nil || got != kind {
			t.Fatalf("ParseKind(%q) = %q, %v", kind, got, err)
		}
	}
	if _, err := ParseKind("otp"); !errors.Is(err, ErrInvalidKind) {
		t.Fatalf("ParseKind() error = %v, want %v", err, ErrInvalidKind)
	}
}

func TestSecretValidate(t *testing.T) {
	tests := []struct {
		name    string
		secret  Secret
		wantErr error
	}{
		{name: "credentials", secret: Secret{Name: "site", Kind: KindCredentials, Credentials: Credentials{Login: "gopher", Password: "secret"}}},
		{name: "password only", secret: Secret{Name: "site", Kind: KindCredentials, Credentials: Credentials{Password: "secret"}}},
		{name: "text", secret: Secret{Name: "note", Kind: KindText, Text: "text"}},
		{name: "binary", secret: Secret{Name: "file", Kind: KindBinary, Binary: Binary{Content: []byte{0}}}},
		{name: "card", secret: Secret{Name: "card", Kind: KindCard, Card: Card{Number: "4111111111111111"}}},
		{name: "empty name", secret: Secret{Name: " ", Kind: KindText, Text: "text"}, wantErr: ErrInvalidName},
		{name: "unknown kind", secret: Secret{Name: "name", Kind: "otp"}, wantErr: ErrInvalidKind},
		{name: "empty credentials", secret: Secret{Name: "site", Kind: KindCredentials}, wantErr: ErrEmptyData},
		{name: "empty text", secret: Secret{Name: "note", Kind: KindText}, wantErr: ErrEmptyData},
		{name: "empty binary", secret: Secret{Name: "file", Kind: KindBinary}, wantErr: ErrEmptyData},
		{name: "invalid card", secret: Secret{Name: "card", Kind: KindCard, Card: Card{Number: "4111111111111112"}}, wantErr: ErrInvalidCardNumber},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.secret.Validate(); !errors.Is(err, test.wantErr) {
				t.Fatalf("Validate() error = %v, want %v", err, test.wantErr)
			}
		})
	}
}
