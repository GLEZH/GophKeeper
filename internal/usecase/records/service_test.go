package records

import (
	"context"
	"errors"
	"testing"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
)

const testID = "3f2c1d0e-9a4b-4c6d-8e7f-0123456789ab"

type fakeStore struct {
	result record.Record
	items  []record.Record
	err    error
	id     record.ID
	calls  int
}

func (f *fakeStore) Save(_ context.Context, _ user.ID, id record.ID, _ []byte, _ int64) (record.Record, error) {
	f.id = id
	f.calls++
	return f.result, f.err
}

func (f *fakeStore) Delete(_ context.Context, _ user.ID, id record.ID, _ int64) (record.Record, error) {
	f.id = id
	f.calls++
	return f.result, f.err
}

func (f *fakeStore) Get(_ context.Context, _ user.ID, id record.ID) (record.Record, error) {
	f.id = id
	f.calls++
	return f.result, f.err
}

func (f *fakeStore) Changes(context.Context, user.ID, int64) ([]record.Record, int64, error) {
	f.calls++
	return f.items, 7, f.err
}

func TestServiceSave(t *testing.T) {
	tests := []struct {
		name    string
		id      string
		payload []byte
		version int64
		wantErr error
	}{
		{name: "create", id: testID, payload: []byte("payload")},
		{name: "update", id: testID, payload: []byte("payload"), version: 3},
		{name: "upper case id", id: "3F2C1D0E-9A4B-4C6D-8E7F-0123456789AB", payload: []byte("payload")},
		{name: "invalid id", id: "record", payload: []byte("payload"), wantErr: record.ErrInvalidID},
		{name: "negative version", id: testID, payload: []byte("payload"), version: -1, wantErr: record.ErrInvalidVersion},
		{name: "empty payload", id: testID, wantErr: record.ErrEmptyPayload},
		{name: "large payload", id: testID, payload: make([]byte, record.MaxPayloadSize+1), wantErr: record.ErrPayloadTooLarge},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &fakeStore{result: record.Record{Version: test.version + 1}}
			got, err := NewService(store).Save(context.Background(), 1, test.id, test.payload, test.version)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("Save() error = %v, want %v", err, test.wantErr)
			}
			if test.wantErr != nil {
				if store.calls != 0 {
					t.Fatal("store is called for invalid input")
				}
				return
			}
			if got.Version != test.version+1 || store.id != testID {
				t.Fatalf("Save() = %+v, stored id %q", got, store.id)
			}
		})
	}

	store := &fakeStore{err: record.ErrVersionConflict}
	if _, err := NewService(store).Save(context.Background(), 1, testID, []byte("payload"), 1); !errors.Is(err, record.ErrVersionConflict) {
		t.Fatalf("Save() error = %v", err)
	}
}

func TestServiceDelete(t *testing.T) {
	store := &fakeStore{result: record.Record{Deleted: true}}
	service := NewService(store)
	got, err := service.Delete(context.Background(), 1, testID, 2)
	if err != nil || !got.Deleted || store.id != testID {
		t.Fatalf("Delete() = %+v, %v", got, err)
	}
	if _, err = service.Delete(context.Background(), 1, "record", 2); !errors.Is(err, record.ErrInvalidID) {
		t.Fatalf("Delete() error = %v", err)
	}
	for _, version := range []int64{0, -1} {
		if _, err = service.Delete(context.Background(), 1, testID, version); !errors.Is(err, record.ErrInvalidVersion) {
			t.Fatalf("Delete() error = %v", err)
		}
	}
	if store.calls != 1 {
		t.Fatalf("store calls = %d, want 1", store.calls)
	}
}

func TestServiceGet(t *testing.T) {
	store := &fakeStore{result: record.Record{Payload: []byte("payload")}}
	service := NewService(store)
	got, err := service.Get(context.Background(), 1, testID)
	if err != nil || string(got.Payload) != "payload" || store.id != testID {
		t.Fatalf("Get() = %+v, %v", got, err)
	}
	if _, err = service.Get(context.Background(), 1, ""); !errors.Is(err, record.ErrInvalidID) {
		t.Fatalf("Get() error = %v", err)
	}
	store.err = record.ErrNotFound
	if _, err = service.Get(context.Background(), 1, testID); !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("Get() error = %v", err)
	}
}

func TestServiceChanges(t *testing.T) {
	store := &fakeStore{items: []record.Record{{ID: testID, Version: 1, Revision: 7}}}
	service := NewService(store)
	items, revision, err := service.Changes(context.Background(), 1, 0)
	if err != nil || len(items) != 1 || revision != 7 {
		t.Fatalf("Changes() = %+v, %d, %v", items, revision, err)
	}
	if _, _, err = service.Changes(context.Background(), 1, -1); !errors.Is(err, record.ErrInvalidRevision) {
		t.Fatalf("Changes() error = %v", err)
	}
	if store.calls != 1 {
		t.Fatalf("store calls = %d, want 1", store.calls)
	}
}
