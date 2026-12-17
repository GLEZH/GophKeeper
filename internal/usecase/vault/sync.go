package vault

import (
	"bytes"
	"context"
	"errors"
	"slices"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
)

// conflictSuffix is added to the name of a local change that lost to a server change
const conflictSuffix = " (conflict)"

// SyncResult counts what a synchronization did
//
// Conflicts counts local changes kept as separate secrets, Pending counts local
// changes that lost a race with another client and wait for the next synchronization
type SyncResult struct {
	Pulled    int
	Pushed    int
	Conflicts int
	Pending   int
}

// Sync downloads the changes made by other clients and uploads the local ones
//
// When a secret was changed both locally and on the server, the server version
// wins and the local one is kept as a new secret with a name suffix, so no data
// is lost. The progress made before an error is saved
func (s *Service) Sync(ctx context.Context, password string) (SyncResult, error) {
	state, keys, err := s.unlock(password)
	if err != nil {
		return SyncResult{}, err
	}
	var result SyncResult
	syncErr := s.pull(ctx, &state, keys, &result)
	if syncErr == nil {
		syncErr = s.push(ctx, &state, &result)
	}
	if err = s.store.Save(state); err != nil {
		return result, errors.Join(syncErr, err)
	}
	return result, syncErr
}

func (s *Service) pull(ctx context.Context, state *State, keys Keys, result *SyncResult) error {
	changes, revision, err := s.server.ListChanges(ctx, state.Token, state.Revision)
	if err != nil {
		return err
	}
	for _, change := range changes {
		index := indexOf(state.Entries, change.ID)
		if index >= 0 && state.Entries[index].Version == change.Version {
			continue
		}
		if index < 0 && change.Deleted {
			continue
		}
		remote := change
		if !change.Deleted {
			if remote, err = s.server.GetRecord(ctx, state.Token, change.ID); err != nil {
				return err
			}
		}
		if index >= 0 {
			local := state.Entries[index]
			// An equal payload means the server already has this local change: its confirmation was lost
			if local.Dirty && !local.Deleted && !bytes.Equal(local.Payload, remote.Payload) {
				preserved, copyErr := s.conflictCopy(keys, local)
				if copyErr != nil {
					return copyErr
				}
				state.Entries = append(state.Entries, preserved)
				result.Conflicts++
			}
			state.Entries = slices.Delete(state.Entries, index, index+1)
		}
		if !remote.Deleted {
			state.Entries = append(state.Entries, Entry{ID: change.ID, Payload: remote.Payload, Version: remote.Version})
		}
		result.Pulled++
	}
	state.Revision = revision
	return nil
}

// conflictCopy turns a local change into a new secret that is uploaded as a separate record
func (s *Service) conflictCopy(keys Keys, local Entry) (Entry, error) {
	value, err := s.open(keys, local)
	if err != nil {
		return Entry{}, err
	}
	value.Name += conflictSuffix
	id, err := s.newID()
	if err != nil {
		return Entry{}, err
	}
	payload, err := s.seal(keys, id, value)
	if err != nil {
		return Entry{}, err
	}
	return Entry{ID: id, Payload: payload, Dirty: true}, nil
}

func (s *Service) push(ctx context.Context, state *State, result *SyncResult) error {
	for index := 0; index < len(state.Entries); {
		entry := state.Entries[index]
		if !entry.Dirty {
			index++
			continue
		}
		if entry.Deleted {
			_, err := s.server.DeleteRecord(ctx, state.Token, entry.ID, entry.Version)
			switch {
			case err == nil, errors.Is(err, record.ErrNotFound):
				state.Entries = slices.Delete(state.Entries, index, index+1)
				result.Pushed++
				continue
			case errors.Is(err, record.ErrVersionConflict):
				// Another client changed the record meanwhile, the next pull resolves it
				result.Pending++
			default:
				return err
			}
			index++
			continue
		}
		saved, err := s.server.SaveRecord(ctx, state.Token, entry.ID, entry.Payload, entry.Version)
		switch {
		case err == nil:
			state.Entries[index].Version, state.Entries[index].Dirty = saved.Version, false
			result.Pushed++
		case errors.Is(err, record.ErrVersionConflict):
			// Another client changed the record meanwhile, the next pull resolves it
			result.Pending++
		default:
			return err
		}
		index++
	}
	return nil
}
