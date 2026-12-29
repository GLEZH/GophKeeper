package secret

import (
	"errors"
	"testing"
)

func TestParseCardNumber(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    CardNumber
		wantErr error
	}{
		{name: "digits", value: "4111111111111111", want: "4111111111111111"},
		{name: "spaces", value: "5555 5555 5555 4444", want: "5555555555554444"},
		{name: "dashes", value: "4111-1111-1111-1111", want: "4111111111111111"},
		{name: "empty", wantErr: ErrInvalidCardNumber},
		{name: "too short", value: "42", wantErr: ErrInvalidCardNumber},
		{name: "too long", value: "41111111111111111111", wantErr: ErrInvalidCardNumber},
		{name: "letters", value: "4111a11111111111", wantErr: ErrInvalidCardNumber},
		{name: "wrong check digit", value: "4111111111111112", wantErr: ErrInvalidCardNumber},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := ParseCardNumber(test.value)
			if !errors.Is(err, test.wantErr) || got.String() != test.want.String() {
				t.Fatalf("ParseCardNumber() = %q, %v, want %q, %v", got, err, test.want, test.wantErr)
			}
		})
	}
}

func TestCardValidate(t *testing.T) {
	tests := []struct {
		name    string
		card    Card
		wantErr error
	}{
		{name: "number only", card: Card{Number: "4111111111111111"}},
		{name: "full", card: Card{Number: "4111111111111111", Holder: "GOPHER", Expiry: "12/30", CVV: "123"}},
		{name: "four digit code", card: Card{Number: "4111111111111111", CVV: "1234"}},
		{name: "invalid number", card: Card{Number: "1"}, wantErr: ErrInvalidCardNumber},
		{name: "invalid month", card: Card{Number: "4111111111111111", Expiry: "13/30"}, wantErr: ErrInvalidCardExpiry},
		{name: "invalid expiry form", card: Card{Number: "4111111111111111", Expiry: "2030-12"}, wantErr: ErrInvalidCardExpiry},
		{name: "short code", card: Card{Number: "4111111111111111", CVV: "12"}, wantErr: ErrInvalidCardCode},
		{name: "letters in code", card: Card{Number: "4111111111111111", CVV: "12a"}, wantErr: ErrInvalidCardCode},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.card.Validate(); !errors.Is(err, test.wantErr) {
				t.Fatalf("Validate() error = %v, want %v", err, test.wantErr)
			}
		})
	}
}
