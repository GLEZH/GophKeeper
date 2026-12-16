package vault

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
)

func TestSyncBetweenClients(t *testing.T) {
	server := newFakeServer()
	first, second := newTestClient(t, server), newTestClient(t, server)
	noteID := first.add(t, "note", "text")
	first.add(t, "todo", "list")

	if result := first.sync(t); result != (SyncResult{Pushed: 2}) {
		t.Fatalf("first Sync() = %+v", result)
	}
	if result := second.sync(t); result != (SyncResult{Pulled: 2}) {
		t.Fatalf("second Sync() = %+v", result)
	}
	want := map[string]string{"note": "text", "todo": "list"}
	if got := second.texts(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("second client secrets = %v, want %v", got, want)
	}
	items, err := second.service.List(testPassword)
	if err != nil || !items[0].Synced || !items[1].Synced {
		t.Fatalf("List() = %+v, %v", items, err)
	}

	if err = second.service.Update(testPassword, noteID, textSecret("note", "updated")); err != nil {
		t.Fatal(err)
	}
	if err = second.service.Delete(testPassword, "todo"); err != nil {
		t.Fatal(err)
	}
	if got := second.texts(t); !reflect.DeepEqual(got, map[string]string{"note": "updated"}) {
		t.Fatalf("second client secrets before sync = %v", got)
	}
	if result := second.sync(t); result != (SyncResult{Pushed: 2}) {
		t.Fatalf("second Sync() = %+v", result)
	}
	if len(second.store.state.Entries) != 1 {
		t.Fatalf("deletion mark is kept after sync: %+v", second.store.state.Entries)
	}
	if result := first.sync(t); result != (SyncResult{Pulled: 2}) {
		t.Fatalf("first Sync() = %+v", result)
	}
	if got := first.texts(t); !reflect.DeepEqual(got, map[string]string{"note": "updated"}) {
		t.Fatalf("first client secrets = %v", got)
	}

	// Own changes come back in the change list and must not be downloaded again
	server.gets = 0
	if result := second.sync(t); result != (SyncResult{}) || server.gets != 0 {
		t.Fatalf("idle Sync() = %+v, downloads %d", result, server.gets)
	}
}

func TestSyncConflictKeepsBothVersions(t *testing.T) {
	server := newFakeServer()
	first, second := newTestClient(t, server), newTestClient(t, server)
	noteID := first.add(t, "note", "text")
	first.sync(t)
	second.sync(t)

	if err := first.service.Update(testPassword, noteID, textSecret("note", "from first")); err != nil {
		t.Fatal(err)
	}
	if err := second.service.Update(testPassword, noteID, textSecret("note", "from second")); err != nil {
		t.Fatal(err)
	}
	first.sync(t)
	if result := second.sync(t); result != (SyncResult{Pulled: 1, Pushed: 1, Conflicts: 1}) {
		t.Fatalf("second Sync() = %+v", result)
	}
	want := map[string]string{"note": "from first", "note (conflict)": "from second"}
	if got := second.texts(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("second client secrets = %v, want %v", got, want)
	}
	first.sync(t)
	if got := first.texts(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("first client secrets = %v, want %v", got, want)
	}
}

func TestSyncLocalChangeOfDeletedRecord(t *testing.T) {
	server := newFakeServer()
	first, second := newTestClient(t, server), newTestClient(t, server)
	noteID := first.add(t, "note", "text")
	first.sync(t)
	second.sync(t)

	if err := first.service.Delete(testPassword, "note"); err != nil {
		t.Fatal(err)
	}
	first.sync(t)
	if err := second.service.Update(testPassword, noteID, textSecret("note", "edited")); err != nil {
		t.Fatal(err)
	}
	if result := second.sync(t); result != (SyncResult{Pulled: 1, Pushed: 1, Conflicts: 1}) {
		t.Fatalf("second Sync() = %+v", result)
	}
	if got := second.texts(t); !reflect.DeepEqual(got, map[string]string{"note (conflict)": "edited"}) {
		t.Fatalf("second client secrets = %v", got)
	}
}

func TestSyncLocalDeletionOfChangedRecord(t *testing.T) {
	server := newFakeServer()
	first, second := newTestClient(t, server), newTestClient(t, server)
	noteID := first.add(t, "note", "text")
	first.sync(t)
	second.sync(t)

	if err := first.service.Update(testPassword, noteID, textSecret("note", "edited")); err != nil {
		t.Fatal(err)
	}
	first.sync(t)
	if err := second.service.Delete(testPassword, "note"); err != nil {
		t.Fatal(err)
	}
	if result := second.sync(t); result != (SyncResult{Pulled: 1}) {
		t.Fatalf("second Sync() = %+v", result)
	}
	if got := second.texts(t); !reflect.DeepEqual(got, map[string]string{"note": "edited"}) {
		t.Fatalf("second client secrets = %v", got)
	}
}

func TestSyncDeletionOnBothClients(t *testing.T) {
	server := newFakeServer()
	first, second := newTestClient(t, server), newTestClient(t, server)
	first.add(t, "note", "text")
	first.sync(t)
	second.sync(t)
	for _, client := range []*testClient{first, second} {
		if err := client.service.Delete(testPassword, "note"); err != nil {
			t.Fatal(err)
		}
	}
	first.sync(t)
	if result := second.sync(t); result != (SyncResult{Pulled: 1}) {
		t.Fatalf("second Sync() = %+v", result)
	}
	if len(second.store.state.Entries) != 0 {
		t.Fatalf("entries = %+v", second.store.state.Entries)
	}
}

func TestSyncAfterLostConfirmation(t *testing.T) {
	server := newFakeServer()
	client := newTestClient(t, server)
	client.add(t, "note", "text")
	server.loseSave = true
	if _, err := client.service.Sync(context.Background(), testPassword); err == nil {
		t.Fatal("Sync() error = nil")
	}
	if !client.store.state.Entries[0].Dirty {
		t.Fatal("change is not kept after a failed upload")
	}
	if result := client.sync(t); result != (SyncResult{Pulled: 1}) {
		t.Fatalf("Sync() = %+v", result)
	}
	if got := client.texts(t); !reflect.DeepEqual(got, map[string]string{"note": "text"}) {
		t.Fatalf("secrets = %v", got)
	}
	if entry := client.store.state.Entries[0]; entry.Dirty || entry.Version != 1 {
		t.Fatalf("entry = %+v", entry)
	}
}

func TestSyncUploadRace(t *testing.T) {
	server := newFakeServer()
	first, second := newTestClient(t, server), newTestClient(t, server)
	noteID := first.add(t, "note", "text")
	todoID := first.add(t, "todo", "list")
	first.sync(t)
	second.sync(t)

	if err := second.service.Update(testPassword, noteID, textSecret("note", "from second")); err != nil {
		t.Fatal(err)
	}
	if err := second.service.Delete(testPassword, "todo"); err != nil {
		t.Fatal(err)
	}
	// The first client uploads its changes right after the second one received the change list
	server.afterList = func() {
		if err := first.service.Update(testPassword, noteID, textSecret("note", "from first")); err != nil {
			t.Error(err)
		}
		if err := first.service.Update(testPassword, todoID, textSecret("todo", "longer list")); err != nil {
			t.Error(err)
		}
		first.sync(t)
	}
	if result := second.sync(t); result != (SyncResult{Conflicts: 2}) {
		t.Fatalf("second Sync() = %+v", result)
	}
	if result := second.sync(t); result != (SyncResult{Pulled: 2, Pushed: 1, Conflicts: 1}) {
		t.Fatalf("repeated second Sync() = %+v", result)
	}
	want := map[string]string{"note": "from first", "note (conflict)": "from second", "todo": "longer list"}
	if got := second.texts(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("second client secrets = %v, want %v", got, want)
	}
}

func TestSyncDeletionOfMissingRecord(t *testing.T) {
	server := newFakeServer()
	client := newTestClient(t, server)
	noteID := client.add(t, "note", "text")
	client.sync(t)
	if err := client.service.Delete(testPassword, "note"); err != nil {
		t.Fatal(err)
	}
	delete(server.records, noteID)
	if result := client.sync(t); result != (SyncResult{Pushed: 1}) {
		t.Fatalf("Sync() = %+v", result)
	}
	if len(client.store.state.Entries) != 0 {
		t.Fatalf("entries = %+v", client.store.state.Entries)
	}
}

func TestSyncFailures(t *testing.T) {
	failure := errors.New("failure")
	tests := []struct {
		name    string
		setup   func(server *fakeServer, client *testClient)
		wantErr error
	}{
		{name: "list", setup: func(server *fakeServer, _ *testClient) { server.listErr = failure }, wantErr: failure},
		{name: "unauthenticated", setup: func(server *fakeServer, _ *testClient) { server.listErr = user.ErrUnauthenticated }, wantErr: user.ErrUnauthenticated},
		{name: "get", setup: func(server *fakeServer, _ *testClient) { server.getErr = failure }, wantErr: failure},
		{name: "save", setup: func(server *fakeServer, _ *testClient) { server.saveErr = failure }, wantErr: failure},
		{name: "delete", setup: func(server *fakeServer, _ *testClient) { server.deleteErr = failure }, wantErr: failure},
		{name: "store", setup: func(_ *fakeServer, client *testClient) { client.store.saveErr = failure }, wantErr: failure},
		{name: "conflict copy id", setup: func(_ *fakeServer, client *testClient) {
			client.service.newID = func() (record.ID, error) { return "", failure }
		}, wantErr: failure},
		{name: "conflict copy decode", setup: func(_ *fakeServer, client *testClient) { client.codec.decodeErr = failure }, wantErr: failure},
		{name: "conflict copy encode", setup: func(_ *fakeServer, client *testClient) { client.codec.encodeErr = failure }, wantErr: failure},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := newFakeServer()
			other, client := newTestClient(t, server), newTestClient(t, server)
			sharedID := other.add(t, "shared", "text")
			removedID := other.add(t, "removed", "text")
			other.sync(t)
			client.sync(t)
			// The client has a conflicting change, a deletion and a new secret to upload
			if err := other.service.Update(testPassword, sharedID, textSecret("shared", "from other")); err != nil {
				t.Fatal(err)
			}
			other.sync(t)
			if err := client.service.Update(testPassword, sharedID, textSecret("shared", "from client")); err != nil {
				t.Fatal(err)
			}
			if err := client.service.Delete(testPassword, removedID.String()); err != nil {
				t.Fatal(err)
			}
			client.add(t, "new", "text")
			saves := client.store.saves

			test.setup(server, client)
			if _, err := client.service.Sync(context.Background(), testPassword); !errors.Is(err, test.wantErr) {
				t.Fatalf("Sync() error = %v, want %v", err, test.wantErr)
			}
			if test.name != "store" && client.store.saves != saves+1 {
				t.Fatal("progress is not saved after a failure")
			}
		})
	}
}
