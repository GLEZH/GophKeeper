// Package records stores the encrypted records of a user and lists their changes
package records

import (
	"context"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
)

// Service validates and stores encrypted records
type Service struct {
	store store
}

// NewService creates a record service
func NewService(store store) *Service {
	return &Service{store: store}
}

// Save creates a record when version is zero or replaces the payload of the given version
//
// A version that differs from the stored one is rejected with record.ErrVersionConflict
func (s *Service) Save(ctx context.Context, userID user.ID, id string, payload []byte, version int64) (record.Record, error) {
	recordID, err := record.ParseID(id)
	if err != nil {
		return record.Record{}, err
	}
	if version < 0 {
		return record.Record{}, record.ErrInvalidVersion
	}
	if err = record.CheckPayload(payload); err != nil {
		return record.Record{}, err
	}
	return s.store.Save(ctx, userID, recordID, payload, version)
}

// Delete marks the given version of a record as deleted
func (s *Service) Delete(ctx context.Context, userID user.ID, id string, version int64) (record.Record, error) {
	recordID, err := record.ParseID(id)
	if err != nil {
		return record.Record{}, err
	}
	if version <= 0 {
		return record.Record{}, record.ErrInvalidVersion
	}
	return s.store.Delete(ctx, userID, recordID, version)
}

// Get returns a record with its payload
func (s *Service) Get(ctx context.Context, userID user.ID, id string) (record.Record, error) {
	recordID, err := record.ParseID(id)
	if err != nil {
		return record.Record{}, err
	}
	return s.store.Get(ctx, userID, recordID)
}

// Changes returns the records changed after the given revision without payloads and the current revision of the user
func (s *Service) Changes(ctx context.Context, userID user.ID, since int64) ([]record.Record, int64, error) {
	if since < 0 {
		return nil, 0, record.ErrInvalidRevision
	}
	return s.store.Changes(ctx, userID, since)
}
