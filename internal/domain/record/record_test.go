package record

import (
	"errors"
	"testing"
)

func TestParseID(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    ID
		wantErr error
	}{
		{name: "canonical", value: "3f2c1d0e-9a4b-4c6d-8e7f-0123456789ab", want: "3f2c1d0e-9a4b-4c6d-8e7f-0123456789ab"},
		{name: "upper case", value: "3F2C1D0E-9A4B-4C6D-8E7F-0123456789AB", want: "3f2c1d0e-9a4b-4c6d-8e7f-0123456789ab"},
		{name: "empty", wantErr: ErrInvalidID},
		{name: "not a uuid", value: "record", wantErr: ErrInvalidID},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := ParseID(test.value)
			if !errors.Is(err, test.wantErr) || got != test.want {
				t.Fatalf("ParseID() = %q, %v, want %q, %v", got, err, test.want, test.wantErr)
			}
		})
	}
}

func TestNewID(t *testing.T) {
	first, err := NewID()
	if err != nil {
		t.Fatalf("NewID() error = %v", err)
	}
	second, err := NewID()
	if err != nil || first == second {
		t.Fatalf("NewID() = %q, %v, first %q", second, err, first)
	}
	parsed, err := ParseID(first.String())
	if err != nil || parsed != first {
		t.Fatalf("ParseID() = %q, %v, want %q", parsed, err, first)
	}
}

func TestCheckPayload(t *testing.T) {
	tests := []struct {
		name    string
		payload []byte
		wantErr error
	}{
		{name: "valid", payload: []byte("payload")},
		{name: "limit", payload: make([]byte, MaxPayloadSize)},
		{name: "empty", wantErr: ErrEmptyPayload},
		{name: "too large", payload: make([]byte, MaxPayloadSize+1), wantErr: ErrPayloadTooLarge},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := CheckPayload(test.payload); !errors.Is(err, test.wantErr) {
				t.Fatalf("CheckPayload() error = %v, want %v", err, test.wantErr)
			}
		})
	}
}
