package vault

import (
	"context"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/secret"
)

// Keys are derived from the login and the master password, only Auth is sent to the server
type Keys struct {
	Auth       string
	Encryption []byte
}

// Entry is a local encrypted record, Version is the last known server version and Dirty marks an unsent change
type Entry struct {
	ID      record.ID
	Payload []byte
	Version int64
	Dirty   bool
	Deleted bool
}

// State is the local vault, KeyCheck detects a wrong master password without the server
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
