// Package filestore keeps the client vault in a local file
package filestore

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/usecase/vault"
)

const (
	fileName = "vault.json"
	dirMode  = 0o700
	fileMode = 0o600
)

// Store reads and writes the vault file
//
// Secrets are stored encrypted, the access token is the only sensitive value kept as is
type Store struct {
	path string
}

type stateFile struct {
	Login    string      `json:"login"`
	Token    string      `json:"token"`
	KeyCheck []byte      `json:"key_check"`
	Revision int64       `json:"revision"`
	Entries  []entryFile `json:"entries"`
}

type entryFile struct {
	ID      string `json:"id"`
	Payload []byte `json:"payload,omitempty"`
	Version int64  `json:"version"`
	Dirty   bool   `json:"dirty,omitempty"`
	Deleted bool   `json:"deleted,omitempty"`
}

// New creates a store that keeps the vault file in the given directory
func New(dir string) *Store {
	return &Store{path: filepath.Join(dir, fileName)}
}

// Load reads the vault, a missing file is an empty vault
func (s *Store) Load() (vault.State, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return vault.State{}, nil
	}
	if err != nil {
		return vault.State{}, fmt.Errorf("read vault file: %w", err)
	}
	var stored stateFile
	if err = json.Unmarshal(data, &stored); err != nil {
		return vault.State{}, fmt.Errorf("parse vault file: %w", err)
	}
	state := vault.State{
		Login:    stored.Login,
		Token:    stored.Token,
		KeyCheck: stored.KeyCheck,
		Revision: stored.Revision,
		Entries:  make([]vault.Entry, 0, len(stored.Entries)),
	}
	for _, entry := range stored.Entries {
		state.Entries = append(state.Entries, vault.Entry{
			ID:      record.ID(entry.ID),
			Payload: entry.Payload,
			Version: entry.Version,
			Dirty:   entry.Dirty,
			Deleted: entry.Deleted,
		})
	}
	return state, nil
}

// Save replaces the vault file
//
// The data is written to a temporary file first, so a failure never leaves a half-written vault
func (s *Store) Save(state vault.State) error {
	stored := stateFile{
		Login:    state.Login,
		Token:    state.Token,
		KeyCheck: state.KeyCheck,
		Revision: state.Revision,
		Entries:  make([]entryFile, 0, len(state.Entries)),
	}
	for _, entry := range state.Entries {
		stored.Entries = append(stored.Entries, entryFile{
			ID:      entry.ID.String(),
			Payload: entry.Payload,
			Version: entry.Version,
			Dirty:   entry.Dirty,
			Deleted: entry.Deleted,
		})
	}
	data, err := json.Marshal(stored)
	if err != nil {
		return fmt.Errorf("marshal vault: %w", err)
	}

	dir := filepath.Dir(s.path)
	if err = os.MkdirAll(dir, dirMode); err != nil {
		return fmt.Errorf("create vault directory: %w", err)
	}
	tmpFile, err := os.CreateTemp(dir, ".vault-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}

	tmpName := tmpFile.Name()
	if _, err = tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("write temp file: %w", err)
	}

	if err = tmpFile.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temp file: %w", err)
	}

	if err = os.Chmod(tmpName, fileMode); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("chmod temp file: %w", err)
	}

	if err = os.Rename(tmpName, s.path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("rename temp file: %w", err)
	}

	return nil
}

// Clear removes the vault file
func (s *Store) Clear() error {
	err := os.Remove(s.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove vault file: %w", err)
	}
	return nil
}
