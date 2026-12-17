package codec

import (
	"errors"
	"reflect"
	"testing"

	pb "github.com/GLEZH/GophKeeper/api"
	"github.com/GLEZH/GophKeeper/internal/domain/secret"
	"google.golang.org/protobuf/proto"
)

func TestCodec(t *testing.T) {
	tests := []struct {
		name   string
		secret secret.Secret
	}{
		{name: "credentials", secret: secret.Secret{Name: "site", Metadata: "https://example.com", Kind: secret.KindCredentials, Credentials: secret.Credentials{Login: "gopher", Password: "secret"}}},
		{name: "text", secret: secret.Secret{Name: "note", Metadata: "codes: 1, 2", Kind: secret.KindText, Text: "first line\nsecond line"}},
		{name: "binary", secret: secret.Secret{Name: "key", Kind: secret.KindBinary, Binary: secret.Binary{Filename: "id_rsa", Content: []byte{0, 1, 2, 255}}}},
		{name: "card", secret: secret.Secret{Name: "card", Metadata: "bank", Kind: secret.KindCard, Card: secret.Card{Number: "4111111111111111", Holder: "GOPHER", Expiry: "12/30", CVV: "123"}}},
	}
	codec := New()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data, err := codec.Encode(test.secret)
			if err != nil {
				t.Fatalf("Encode() error = %v", err)
			}
			got, err := codec.Decode(data)
			if err != nil || !reflect.DeepEqual(got, test.secret) {
				t.Fatalf("Decode() = %+v, %v, want %+v", got, err, test.secret)
			}
		})
	}
}

func TestCodecErrors(t *testing.T) {
	codec := New()
	if _, err := codec.Encode(secret.Secret{Name: "name", Kind: "otp"}); !errors.Is(err, secret.ErrInvalidKind) {
		t.Fatalf("Encode() error = %v", err)
	}
	if _, err := codec.Decode([]byte{0xff}); err == nil {
		t.Fatal("Decode() of invalid data error = nil")
	}
	withoutData, err := proto.Marshal(pb.Secret_builder{Name: "name"}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = codec.Decode(withoutData); !errors.Is(err, secret.ErrInvalidKind) {
		t.Fatalf("Decode() error = %v", err)
	}
}
