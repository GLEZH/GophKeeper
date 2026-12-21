package postgres

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
)

const (
	testSchema   = "gophkeeper_test"
	secondSchema = "gophkeeper_test_second"
)

func testDatabase(t *testing.T) *Database {
	t.Helper()
	return schemaDatabase(t, testSchema)
}

// schemaDatabase connects to an empty schema that is dropped after the test
func schemaDatabase(t *testing.T, schema string) *Database {
	t.Helper()
	uri := os.Getenv("TEST_DATABASE_URI")
	if uri == "" {
		t.Skip("TEST_DATABASE_URI is not set")
	}
	database, err := NewDatabase(t.Context(), isolatedURI(uri, schema))
	if err != nil {
		t.Fatal(err)
	}
	if err = resetSchema(database, schema); err != nil {
		database.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = resetSchema(database, schema)
		database.Close()
	})
	return database
}

func isolatedURI(uri, schema string) string {
	separator := "?"
	if strings.Contains(uri, "?") {
		separator = "&"
	}
	return uri + separator + "search_path=" + schema
}

// resetSchema runs in Cleanup too, when t.Context is already cancelled
func resetSchema(database *Database, schema string) error {
	_, err := database.pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS `+schema+` CASCADE; CREATE SCHEMA `+schema)
	return err
}

func testStore(t *testing.T) *Store {
	t.Helper()
	database := testDatabase(t)
	if err := database.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return NewStore(database.Pool())
}

func TestMigrations(t *testing.T) {
	database := testDatabase(t)
	if err := database.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"users", "records"} {
		var exists bool
		if err := database.pool.QueryRow(t.Context(), `SELECT to_regclass($1) IS NOT NULL`, testSchema+"."+table).Scan(&exists); err != nil || !exists {
			t.Fatalf("table %s exists=%t error=%v", table, exists, err)
		}
	}
	if err := database.Down(t.Context()); err != nil {
		t.Fatal(err)
	}
	var exists bool
	if err := database.pool.QueryRow(t.Context(), `SELECT to_regclass($1) IS NOT NULL`, testSchema+".users").Scan(&exists); err != nil || exists {
		t.Fatalf("users after down exists=%t error=%v", exists, err)
	}
	if err := database.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if database.Pool() == nil {
		t.Fatal("Pool() = nil")
	}
	if err := database.Pool().Ping(t.Context()); err != nil {
		t.Fatalf("pool is closed after migrations: %v", err)
	}
}

func TestMigrationsConcurrently(t *testing.T) {
	databases := []*Database{testDatabase(t), schemaDatabase(t, secondSchema)}
	errs := make([]error, len(databases))
	var wg sync.WaitGroup
	for i, database := range databases {
		wg.Go(func() { errs[i] = database.Migrate(t.Context()) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("Migrate() of database %d error = %v", i, err)
		}
	}
}

func TestMigrationsCancelled(t *testing.T) {
	database := testDatabase(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := database.Migrate(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Migrate() with a cancelled context error = %v", err)
	}
}

func TestStoreUsers(t *testing.T) {
	store := testStore(t)
	ctx := t.Context()
	first, err := store.CreateUser(ctx, "first", "hash")
	if err != nil || first.ID == 0 || first.CreatedAt.IsZero() {
		t.Fatalf("CreateUser() = %+v, %v", first, err)
	}
	if _, err = store.CreateUser(ctx, "first", "hash"); !errors.Is(err, user.ErrLoginTaken) {
		t.Fatalf("duplicate user error = %v", err)
	}
	found, err := store.FindByLogin(ctx, "first")
	if err != nil || found.ID != first.ID || found.PasswordHash != "hash" {
		t.Fatalf("FindByLogin() = %+v, %v", found, err)
	}
	if _, err = store.FindByLogin(ctx, "missing"); !errors.Is(err, user.ErrNotFound) {
		t.Fatalf("missing user error = %v", err)
	}
}

func TestStoreUserLimits(t *testing.T) {
	store := testStore(t)
	ctx := t.Context()
	hash := strings.Repeat("h", 60)
	if _, err := store.CreateUser(ctx, strings.Repeat("л", user.MaxLoginLength), hash); err != nil {
		t.Fatalf("CreateUser() with the longest login error = %v", err)
	}
	if _, err := store.CreateUser(ctx, strings.Repeat("l", user.MaxLoginLength+1), hash); err == nil {
		t.Fatal("CreateUser() with a long login error = nil")
	}
	if _, err := store.CreateUser(ctx, "gopher", hash+"h"); err == nil {
		t.Fatal("CreateUser() with a long hash error = nil")
	}
}

func TestStoreRecords(t *testing.T) {
	store := testStore(t)
	ctx := t.Context()
	owner, err := store.CreateUser(ctx, "owner", "hash")
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateUser(ctx, "other", "hash")
	if err != nil {
		t.Fatal(err)
	}
	firstID, secondID := record.ID("3f2c1d0e-9a4b-4c6d-8e7f-0123456789ab"), record.ID("7b1e4c2a-5d3f-4a6b-9c8d-ba9876543210")

	created, err := store.Save(ctx, owner.ID, firstID, []byte("first"), 0)
	if err != nil || created.Version != 1 || created.Revision != 1 || created.ID != firstID || created.UpdatedAt.IsZero() {
		t.Fatalf("Save() = %+v, %v", created, err)
	}
	if _, err = store.Save(ctx, owner.ID, firstID, []byte("again"), 0); !errors.Is(err, record.ErrVersionConflict) {
		t.Fatalf("duplicate create error = %v", err)
	}
	if _, err = store.Save(ctx, owner.ID, secondID, []byte("missing"), 1); !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("update of missing record error = %v", err)
	}
	if _, err = store.Save(ctx, owner.ID, firstID, []byte("stale"), 5); !errors.Is(err, record.ErrVersionConflict) {
		t.Fatalf("stale update error = %v", err)
	}
	updated, err := store.Save(ctx, owner.ID, firstID, []byte("updated"), 1)
	if err != nil || updated.Version != 2 || updated.Revision <= created.Revision {
		t.Fatalf("Save() update = %+v, %v", updated, err)
	}
	found, err := store.Get(ctx, owner.ID, firstID)
	if err != nil || !bytes.Equal(found.Payload, []byte("updated")) || found.Version != 2 || found.Revision != updated.Revision || found.Deleted {
		t.Fatalf("Get() = %+v, %v", found, err)
	}
	if _, err = store.Get(ctx, other.ID, firstID); !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("Get() of another user error = %v", err)
	}
	if _, err = store.Save(ctx, other.ID, firstID, []byte("other"), 0); err != nil {
		t.Fatalf("Save() with the id of another user error = %v", err)
	}
	second, err := store.Save(ctx, owner.ID, secondID, []byte("second"), 0)
	if err != nil {
		t.Fatal(err)
	}

	changes, revision, err := store.Changes(ctx, owner.ID, 0)
	if err != nil || len(changes) != 2 || revision != second.Revision || changes[0].ID != firstID || changes[1].ID != secondID || changes[0].Payload != nil {
		t.Fatalf("Changes() = %+v, %d, %v", changes, revision, err)
	}
	changes, _, err = store.Changes(ctx, owner.ID, updated.Revision)
	if err != nil || len(changes) != 1 || changes[0].ID != secondID {
		t.Fatalf("Changes() since %d = %+v, %v", updated.Revision, changes, err)
	}
	if changes, _, err = store.Changes(ctx, owner.ID, revision); err != nil || len(changes) != 0 {
		t.Fatalf("Changes() since current revision = %+v, %v", changes, err)
	}

	if _, err = store.Delete(ctx, owner.ID, firstID, 1); !errors.Is(err, record.ErrVersionConflict) {
		t.Fatalf("stale delete error = %v", err)
	}
	if _, err = store.Delete(ctx, owner.ID, record.ID("00000000-0000-4000-8000-000000000000"), 1); !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("delete of missing record error = %v", err)
	}
	deleted, err := store.Delete(ctx, owner.ID, firstID, 2)
	if err != nil || !deleted.Deleted || deleted.Version != 3 || deleted.Revision <= revision {
		t.Fatalf("Delete() = %+v, %v", deleted, err)
	}
	repeated, err := store.Delete(ctx, owner.ID, firstID, 2)
	if err != nil || !repeated.Deleted || repeated.Version != 3 || repeated.Revision != deleted.Revision {
		t.Fatalf("repeated Delete() = %+v, %v", repeated, err)
	}
	found, err = store.Get(ctx, owner.ID, firstID)
	if err != nil || !found.Deleted || len(found.Payload) != 0 {
		t.Fatalf("Get() of deleted record = %+v, %v", found, err)
	}
	if _, err = store.Save(ctx, owner.ID, firstID, []byte("restored"), 3); !errors.Is(err, record.ErrVersionConflict) {
		t.Fatalf("update of deleted record error = %v", err)
	}
	changes, _, err = store.Changes(ctx, owner.ID, revision)
	if err != nil || len(changes) != 1 || changes[0].ID != firstID || !changes[0].Deleted {
		t.Fatalf("Changes() after delete = %+v, %v", changes, err)
	}
}

func TestStoreUnknownUser(t *testing.T) {
	store := testStore(t)
	ctx := t.Context()
	id := record.ID("3f2c1d0e-9a4b-4c6d-8e7f-0123456789ab")
	if _, err := store.Save(ctx, 42, id, []byte("payload"), 0); !errors.Is(err, user.ErrNotFound) {
		t.Fatalf("Save() error = %v", err)
	}
	if _, err := store.Delete(ctx, 42, id, 1); !errors.Is(err, user.ErrNotFound) {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, _, err := store.Changes(ctx, 42, 0); !errors.Is(err, user.ErrNotFound) {
		t.Fatalf("Changes() error = %v", err)
	}
}

func TestSaveIsSerializedBetweenConcurrentCalls(t *testing.T) {
	store := testStore(t)
	ctx := t.Context()
	owner, err := store.CreateUser(ctx, "concurrent", "hash")
	if err != nil {
		t.Fatal(err)
	}
	id := record.ID("3f2c1d0e-9a4b-4c6d-8e7f-0123456789ab")
	if _, err = store.Save(ctx, owner.ID, id, []byte("initial"), 0); err != nil {
		t.Fatal(err)
	}

	const attempts = 8
	start := make(chan struct{})
	results := make(chan error, attempts)
	var group sync.WaitGroup
	for i := 0; i < attempts; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			_, saveErr := store.Save(ctx, owner.ID, id, []byte("update"), 1)
			results <- saveErr
		}()
	}
	close(start)
	group.Wait()
	close(results)

	succeeded := 0
	for err = range results {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, record.ErrVersionConflict):
		default:
			t.Fatalf("Save() = %v", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("successful updates = %d, want 1", succeeded)
	}
	found, err := store.Get(ctx, owner.ID, id)
	if err != nil || found.Version != 2 {
		t.Fatalf("Get() = %+v, %v", found, err)
	}
	// Rejected calls roll back, so the revision counts only the two applied changes
	if _, revision, err := store.Changes(ctx, owner.ID, 0); err != nil || revision != 2 {
		t.Fatalf("revision = %d, %v, want 2", revision, err)
	}
}

func TestNewDatabaseValidation(t *testing.T) {
	if _, err := NewDatabase(t.Context(), ""); err == nil {
		t.Fatal("empty URI error = nil")
	}
	if _, err := NewDatabase(t.Context(), "invalid"); err == nil {
		t.Fatal("invalid URI error = nil")
	}
}
