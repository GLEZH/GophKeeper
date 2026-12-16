package vault

import (
	"context"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/secret"
)

// Keys are derived from the login and the master password
//
// Auth is sent to the server instead of the master password, Encryption never leaves the client
type Keys struct {
	Auth       string
	Encryption []byte
}

// Entry is an encrypted record kept in the local vault
//
// Version is the last server version known to the client, zero for a record
// that was never uploaded. Dirty marks a local change that was not uploaded
// yet, Deleted marks a record removed locally but not on the server
type Entry struct {
	ID      record.ID
	Payload []byte
	Version int64
	Dirty   bool
	Deleted bool
}

// State is the content of the local vault
//
// KeyCheck is a value sealed with the encryption key, it tells a wrong master
// password from a right one without the server. Revision is the last server
// revision received by the client
type State struct {
	Login    string
	Token    string
	KeyCheck []byte
	Revision int64
	Entries  []Entry
}

type server interface {
	Register(ctx context.Context, login, password string) (string, error)
	Login(ctx context.Context, login, password string) (string, error)
	SaveRecord(ctx context.Context, token string, id record.ID, payload []byte, version int64) (record.Record, error)
	DeleteRecord(ctx context.Context, token string, id record.ID, version int64) (record.Record, error)
	GetRecord(ctx context.Context, token string, id record.ID) (record.Record, error)
	ListChanges(ctx context.Context, token string, since int64) ([]record.Record, int64, error)
}

type stateStore interface {
	Load() (State, error)
	Save(state State) error
	Clear() error
}

type keyDeriver interface {
	Derive(login, password string) (Keys, error)
}

type cipher interface {
	Seal(key, plaintext, additional []byte) ([]byte, error)
	Open(key, ciphertext, additional []byte) ([]byte, error)
}

type codec interface {
	Encode(value secret.Secret) ([]byte, error)
	Decode(data []byte) (secret.Secret, error)
}
