package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/secret"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
)

// fakeServer follows the versioning rules of the real server
type fakeServer struct {
	records   map[record.ID]record.Record
	revision  int64
	authErr   error
	listErr   error
	getErr    error
	saveErr   error
	deleteErr error
	// loseSave applies the next save and reports a failure
	loseSave bool
	// afterList runs once after the next ListChanges call
	afterList func()
	gets      int
}

func newFakeServer() *fakeServer {
	return &fakeServer{records: map[record.ID]record.Record{}}
}

func (f *fakeServer) Register(_ context.Context, login, password string) (string, error) {
	return "token:" + login + ":" + password, f.authErr
}

func (f *fakeServer) Login(_ context.Context, login, password string) (string, error) {
	return "token:" + login + ":" + password, f.authErr
}

func (f *fakeServer) SaveRecord(_ context.Context, token string, id record.ID, payload []byte, version int64) (record.Record, error) {
	if token == "" {
		return record.Record{}, user.ErrUnauthenticated
	}
	if f.saveErr != nil {
		return record.Record{}, f.saveErr
	}
	current, ok := f.records[id]
	switch {
	case !ok && version == 0:
	case !ok:
		return record.Record{}, record.ErrNotFound
	case current.Deleted || current.Version != version:
		return record.Record{}, record.ErrVersionConflict
	}
	f.revision++
	saved := record.Record{ID: id, Payload: bytes.Clone(payload), Version: current.Version + 1, Revision: f.revision}
	f.records[id] = saved
	if f.loseSave {
		f.loseSave = false
		return record.Record{}, errors.New("connection lost")
	}
	saved.Payload = nil
	return saved, nil
}

func (f *fakeServer) DeleteRecord(_ context.Context, _ string, id record.ID, version int64) (record.Record, error) {
	if f.deleteErr != nil {
		return record.Record{}, f.deleteErr
	}
	current, ok := f.records[id]
	switch {
	case !ok:
		return record.Record{}, record.ErrNotFound
	case current.Deleted:
		return current, nil
	case current.Version != version:
		return record.Record{}, record.ErrVersionConflict
	}
	f.revision++
	deleted := record.Record{ID: id, Version: current.Version + 1, Revision: f.revision, Deleted: true}
	f.records[id] = deleted
	return deleted, nil
}

func (f *fakeServer) GetRecord(_ context.Context, _ string, id record.ID) (record.Record, error) {
	f.gets++
	if f.getErr != nil {
		return record.Record{}, f.getErr
	}
	found, ok := f.records[id]
	if !ok {
		return record.Record{}, record.ErrNotFound
	}
	found.Payload = bytes.Clone(found.Payload)
	return found, nil
}

func (f *fakeServer) ListChanges(_ context.Context, _ string, since int64) ([]record.Record, int64, error) {
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	items := make([]record.Record, 0)
	for _, item := range f.records {
		if item.Revision > since {
			item.Payload = nil
			items = append(items, item)
		}
	}
	slices.SortFunc(items, func(a, b record.Record) int { return int(a.Revision - b.Revision) })
	revision := f.revision
	if hook := f.afterList; hook != nil {
		f.afterList = nil
		hook()
	}
	return items, revision, nil
}

// fakeStore copies the state like a file does
type fakeStore struct {
	state   State
	loadErr error
	saveErr error
	saves   int
}

func (f *fakeStore) Load() (State, error) {
	return cloneState(f.state), f.loadErr
}

func (f *fakeStore) Save(state State) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.state = cloneState(state)
	f.saves++
	return nil
}

func (f *fakeStore) Clear() error {
	f.state = State{}
	return nil
}

func cloneState(state State) State {
	state.KeyCheck = bytes.Clone(state.KeyCheck)
	entries := make([]Entry, len(state.Entries))
	for i, entry := range state.Entries {
		entry.Payload = bytes.Clone(entry.Payload)
		entries[i] = entry
	}
	state.Entries = entries
	return state
}

type fakeKeys struct {
	err   error
	calls int
}

func (f *fakeKeys) Derive(login, password string) (Keys, error) {
	f.calls++
	return Keys{Auth: "auth:" + password, Encryption: []byte(login + ":" + password)}, f.err
}

// fakeCipher keeps the key and the additional data next to the plaintext and
// makes every sealed value unique like a random nonce does
type fakeCipher struct {
	sealErr error
	seals   int
}

func (f *fakeCipher) Seal(key, plaintext, additional []byte) ([]byte, error) {
	if f.sealErr != nil {
		return nil, f.sealErr
	}
	f.seals++
	return bytes.Join([][]byte{key, additional, []byte(strconv.Itoa(f.seals)), plaintext}, []byte{0}), nil
}

func (f *fakeCipher) Open(key, ciphertext, additional []byte) ([]byte, error) {
	parts := bytes.SplitN(ciphertext, []byte{0}, 4)
	if len(parts) != 4 || !bytes.Equal(parts[0], key) || !bytes.Equal(parts[1], additional) {
		return nil, errors.New("message authentication failed")
	}
	return parts[3], nil
}

type fakeCodec struct {
	encodeErr error
	decodeErr error
}

func (f *fakeCodec) Encode(value secret.Secret) ([]byte, error) {
	if f.encodeErr != nil {
		return nil, f.encodeErr
	}
	return json.Marshal(value)
}

func (f *fakeCodec) Decode(data []byte) (secret.Secret, error) {
	var value secret.Secret
	if f.decodeErr != nil {
		return value, f.decodeErr
	}
	return value, json.Unmarshal(data, &value)
}
