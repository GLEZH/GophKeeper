// Package vault keeps secrets in an encrypted local vault and synchronizes it with the server
package vault

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/secret"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
)

const (
	keyCheckText = "gophkeeper"
	keyCheckInfo = "key check"
)

// Item is a decrypted secret of the local vault
//
// Synced is false while the secret has changes that were not uploaded
type Item struct {
	ID     record.ID
	Secret secret.Secret
	Synced bool
}

// Service manages the local vault of one user
//
// Every operation on secrets takes the master password: the encryption key is
// derived from it and is never stored. The derived keys are remembered only
// for the lifetime of the service, which must not be used concurrently
type Service struct {
	server server
	store  stateStore
	keys   keyDeriver
	cipher cipher
	codec  codec
	newID  func() (record.ID, error)
	cache  unlocked
}

type unlocked struct {
	login    string
	password string
	keys     Keys
}

// NewService creates a vault service
func NewService(server server, store stateStore, keys keyDeriver, cipher cipher, codec codec) *Service {
	return &Service{server: server, store: store, keys: keys, cipher: cipher, codec: codec, newID: record.NewID}
}

// Register creates a user on the server and binds the local vault to it
func (s *Service) Register(ctx context.Context, login, password string) error {
	return s.authorize(ctx, login, password, s.server.Register)
}

// Login authenticates on the server and binds the local vault to the user
//
// Secrets of the same user are kept, the vault of another user is replaced
// unless it has changes that were not uploaded
func (s *Service) Login(ctx context.Context, login, password string) error {
	return s.authorize(ctx, login, password, s.server.Login)
}

func (s *Service) authorize(ctx context.Context, login, password string, call func(ctx context.Context, login, password string) (string, error)) error {
	login = strings.TrimSpace(login)
	if login == "" || password == "" {
		return user.ErrInvalidInput
	}
	if utf8.RuneCountInString(login) > user.MaxLoginLength {
		return user.ErrLoginTooLong
	}
	state, err := s.store.Load()
	if err != nil {
		return err
	}
	if state.Login != "" && state.Login != login && hasUnsynced(state) {
		return ErrUnsyncedChanges
	}
	keys, err := s.derive(login, password)
	if err != nil {
		return err
	}
	token, err := call(ctx, login, keys.Auth)
	if err != nil {
		return err
	}
	keyCheck, err := s.cipher.Seal(keys.Encryption, []byte(keyCheckText), []byte(keyCheckInfo))
	if err != nil {
		return fmt.Errorf("seal key check: %w", err)
	}
	if state.Login != login {
		state = State{}
	}
	state.Login, state.Token, state.KeyCheck = login, token, keyCheck
	return s.store.Save(state)
}

// Logout removes the local vault
//
// Changes that were not uploaded are kept unless force is set
func (s *Service) Logout(force bool) error {
	state, err := s.store.Load()
	if err != nil {
		return err
	}
	if !force && hasUnsynced(state) {
		return ErrUnsyncedChanges
	}
	s.cache = unlocked{}
	return s.store.Clear()
}

// Add encrypts a new secret and stores it in the local vault
func (s *Service) Add(password string, value secret.Secret) (record.ID, error) {
	state, keys, err := s.unlock(password)
	if err != nil {
		return "", err
	}
	id, err := s.newID()
	if err != nil {
		return "", fmt.Errorf("generate record id: %w", err)
	}
	payload, err := s.seal(keys, id, value)
	if err != nil {
		return "", err
	}
	state.Entries = append(state.Entries, Entry{ID: id, Payload: payload, Dirty: true})
	return id, s.store.Save(state)
}

// List decrypts the secrets of the local vault and returns them sorted by name
func (s *Service) List(password string) ([]Item, error) {
	state, keys, err := s.unlock(password)
	if err != nil {
		return nil, err
	}
	return s.items(state, keys)
}

// Get returns a secret by its ID or by its exact name
func (s *Service) Get(password, reference string) (Item, error) {
	state, keys, err := s.unlock(password)
	if err != nil {
		return Item{}, err
	}
	items, err := s.items(state, keys)
	if err != nil {
		return Item{}, err
	}
	return find(items, reference)
}

// Update replaces the content of a secret
func (s *Service) Update(password string, id record.ID, value secret.Secret) error {
	state, keys, err := s.unlock(password)
	if err != nil {
		return err
	}
	index := indexOf(state.Entries, id)
	if index < 0 || state.Entries[index].Deleted {
		return ErrNotFound
	}
	payload, err := s.seal(keys, id, value)
	if err != nil {
		return err
	}
	state.Entries[index].Payload, state.Entries[index].Dirty = payload, true
	return s.store.Save(state)
}

// Delete removes a secret found by its ID or by its exact name
//
// A secret that was uploaded before stays in the vault as a deletion mark until the next synchronization
func (s *Service) Delete(password, reference string) error {
	state, keys, err := s.unlock(password)
	if err != nil {
		return err
	}
	items, err := s.items(state, keys)
	if err != nil {
		return err
	}
	item, err := find(items, reference)
	if err != nil {
		return err
	}
	index := indexOf(state.Entries, item.ID)
	if state.Entries[index].Version == 0 {
		state.Entries = slices.Delete(state.Entries, index, index+1)
	} else {
		state.Entries[index] = Entry{ID: item.ID, Version: state.Entries[index].Version, Dirty: true, Deleted: true}
	}
	return s.store.Save(state)
}

// unlock loads the vault and checks the master password against the stored key check
func (s *Service) unlock(password string) (State, Keys, error) {
	state, err := s.store.Load()
	if err != nil {
		return State{}, Keys{}, err
	}
	if state.Login == "" {
		return State{}, Keys{}, ErrNotLoggedIn
	}
	if password == "" {
		return State{}, Keys{}, ErrInvalidPassword
	}
	keys, err := s.derive(state.Login, password)
	if err != nil {
		return State{}, Keys{}, err
	}
	if _, err = s.cipher.Open(keys.Encryption, state.KeyCheck, []byte(keyCheckInfo)); err != nil {
		return State{}, Keys{}, ErrInvalidPassword
	}
	return state, keys, nil
}

func (s *Service) derive(login, password string) (Keys, error) {
	if s.cache.keys.Encryption != nil && s.cache.login == login && s.cache.password == password {
		return s.cache.keys, nil
	}
	keys, err := s.keys.Derive(login, password)
	if err != nil {
		return Keys{}, fmt.Errorf("derive keys: %w", err)
	}
	s.cache = unlocked{login: login, password: password, keys: keys}
	return keys, nil
}

// seal encodes and encrypts a secret, the record ID is authenticated together with the data
func (s *Service) seal(keys Keys, id record.ID, value secret.Secret) ([]byte, error) {
	if err := value.Validate(); err != nil {
		return nil, err
	}
	plaintext, err := s.codec.Encode(value)
	if err != nil {
		return nil, fmt.Errorf("encode secret: %w", err)
	}
	payload, err := s.cipher.Seal(keys.Encryption, plaintext, []byte(id))
	if err != nil {
		return nil, fmt.Errorf("encrypt secret: %w", err)
	}
	if err = record.CheckPayload(payload); err != nil {
		return nil, err
	}
	return payload, nil
}

func (s *Service) open(keys Keys, entry Entry) (secret.Secret, error) {
	plaintext, err := s.cipher.Open(keys.Encryption, entry.Payload, []byte(entry.ID))
	if err != nil {
		return secret.Secret{}, fmt.Errorf("decrypt record %s: %w", entry.ID, err)
	}
	value, err := s.codec.Decode(plaintext)
	if err != nil {
		return secret.Secret{}, fmt.Errorf("decode record %s: %w", entry.ID, err)
	}
	return value, nil
}

func (s *Service) items(state State, keys Keys) ([]Item, error) {
	items := make([]Item, 0, len(state.Entries))
	for _, entry := range state.Entries {
		if entry.Deleted {
			continue
		}
		value, err := s.open(keys, entry)
		if err != nil {
			return nil, err
		}
		items = append(items, Item{ID: entry.ID, Secret: value, Synced: !entry.Dirty})
	}
	slices.SortFunc(items, func(a, b Item) int {
		if order := strings.Compare(a.Secret.Name, b.Secret.Name); order != 0 {
			return order
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	return items, nil
}

// find looks for a secret by ID first and by exact name after that
func find(items []Item, reference string) (Item, error) {
	if id, err := record.ParseID(reference); err == nil {
		for _, item := range items {
			if item.ID == id {
				return item, nil
			}
		}
	}
	var found []Item
	for _, item := range items {
		if item.Secret.Name == reference {
			found = append(found, item)
		}
	}
	switch len(found) {
	case 0:
		return Item{}, ErrNotFound
	case 1:
		return found[0], nil
	default:
		return Item{}, ErrAmbiguousName
	}
}

func indexOf(entries []Entry, id record.ID) int {
	return slices.IndexFunc(entries, func(entry Entry) bool { return entry.ID == id })
}

func hasUnsynced(state State) bool {
	return slices.ContainsFunc(state.Entries, func(entry Entry) bool { return entry.Dirty })
}
