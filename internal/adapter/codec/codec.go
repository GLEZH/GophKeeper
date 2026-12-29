// Package codec converts secrets to the binary form that is encrypted and stored
package codec

import (
	"fmt"

	pb "github.com/GLEZH/GophKeeper/api"
	"github.com/GLEZH/GophKeeper/internal/domain/secret"
	"google.golang.org/protobuf/proto"
)

// Codec serializes secrets as the Secret protobuf message
type Codec struct{}

// New creates a codec
func New() *Codec {
	return &Codec{}
}

// Encode serializes a secret
func (c *Codec) Encode(value secret.Secret) ([]byte, error) {
	builder := pb.Secret_builder{Name: value.Name, Metadata: value.Metadata}
	switch value.Kind {
	case secret.KindCredentials:
		builder.Credentials = pb.Credentials_builder{Login: value.Credentials.Login, Password: value.Credentials.Password}.Build()
	case secret.KindText:
		builder.Text = pb.Text_builder{Content: value.Text}.Build()
	case secret.KindBinary:
		builder.Binary = pb.Binary_builder{Filename: value.Binary.Filename, Content: value.Binary.Content}.Build()
	case secret.KindCard:
		builder.Card = pb.Card_builder{
			Number: value.Card.Number.String(),
			Holder: value.Card.Holder,
			Expiry: value.Card.Expiry,
			Cvv:    value.Card.CVV,
		}.Build()
	default:
		return nil, secret.ErrInvalidKind
	}
	return proto.Marshal(builder.Build())
}

// Decode restores a secret from its serialized form
func (c *Codec) Decode(data []byte) (secret.Secret, error) {
	message := &pb.Secret{}
	if err := proto.Unmarshal(data, message); err != nil {
		return secret.Secret{}, fmt.Errorf("unmarshal secret: %w", err)
	}
	value := secret.Secret{Name: message.GetName(), Metadata: message.GetMetadata()}
	switch message.WhichData() {
	case pb.Secret_Credentials_case:
		value.Kind = secret.KindCredentials
		value.Credentials = secret.Credentials{Login: message.GetCredentials().GetLogin(), Password: message.GetCredentials().GetPassword()}
	case pb.Secret_Text_case:
		value.Kind = secret.KindText
		value.Text = message.GetText().GetContent()
	case pb.Secret_Binary_case:
		value.Kind = secret.KindBinary
		value.Binary = secret.Binary{Filename: message.GetBinary().GetFilename(), Content: message.GetBinary().GetContent()}
	case pb.Secret_Card_case:
		value.Kind = secret.KindCard
		value.Card = secret.Card{
			Number: secret.CardNumber(message.GetCard().GetNumber()),
			Holder: message.GetCard().GetHolder(),
			Expiry: message.GetCard().GetExpiry(),
			CVV:    message.GetCard().GetCvv(),
		}
	default:
		return secret.Secret{}, secret.ErrInvalidKind
	}
	return value, nil
}
