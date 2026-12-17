package filestore

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/GLEZH/GophKeeper/internal/usecase/vault"
)

func testState() vault.State {
	return vault.State{
		Login:    "gopher",
		Token:    "token",
		KeyCheck: []byte{1, 2, 3},
		Revision: 7,
		Entries: []vault.Entry{
			{ID: "3f2c1d0e-9a4b-4c6d-8e7f-0123456789ab", Payload: []byte{0, 255, 16}, Version: 2},
			{ID: "7b1e4c2a-5d3f-4a6b-9c8d-ba9876543210", Payload: []byte("new"), Dirty: true},
			{ID: "00000000-0000-4000-8000-000000000000", Version: 4, Dirty: true, Deleted: true},
		},
	}
}

func TestStore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "gophkeeper")
	store := New(dir)

	empty, err := store.Load()
	if err != nil || empty.Login != "" || len(empty.Entries) != 0 {
		t.Fatalf("Load() of a missing file = %+v, %v", empty, err)
	}
	want := testState()
	if err = store.Save(want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	got, err := New(dir).Load()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Load() = %+v, %v, want %+v", got, err, want)
	}

	want.Revision, want.Entries = 8, want.Entries[:1]
	if err = store.Save(want); err != nil {
		t.Fatalf("repeated Save() error = %v", err)
	}
	if got, err = store.Load(); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Load() after update = %+v, %v", got, err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != fileName {
		t.Fatalf("vault directory = %v, %v", files, err)
	}

	if err = store.Clear(); err != nil {
		t.Fatalf("Clear() error = %v", err)
	}
	if err = store.Clear(); err != nil {
		t.Fatalf("repeated Clear() error = %v", err)
	}
	if got, err = store.Load(); err != nil || got.Login != "" {
		t.Fatalf("Load() after Clear() = %+v, %v", got, err)
	}
}

func TestStoreFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits")
	}
	dir := filepath.Join(t.TempDir(), "gophkeeper")
	if err := New(dir).Save(testState()); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{dir: dirMode, filepath.Join(dir, fileName): fileMode} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Fatalf("%s mode = %o, want %o", path, got, want)
		}
	}
}

func TestStoreErrors(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte("{"), fileMode); err != nil {
		t.Fatal(err)
	}
	if _, err := New(dir).Load(); err == nil {
		t.Fatal("Load() of a broken file error = nil")
	}

	// A regular file in place of the directory breaks every operation
	blocked := filepath.Join(dir, "file")
	if err := os.WriteFile(blocked, nil, fileMode); err != nil {
		t.Fatal(err)
	}
	store := New(blocked)
	if _, err := store.Load(); err == nil {
		t.Fatal("Load() error = nil")
	}
	if err := store.Save(testState()); err == nil {
		t.Fatal("Save() error = nil")
	}
	if err := store.Clear(); err == nil {
		t.Fatal("Clear() error = nil")
	}

	// A directory in place of the vault file cannot be replaced
	occupied := t.TempDir()
	if err := os.MkdirAll(filepath.Join(occupied, fileName, "child"), dirMode); err != nil {
		t.Fatal(err)
	}
	if err := New(occupied).Save(testState()); err == nil {
		t.Fatal("Save() over a directory error = nil")
	}
	files, err := os.ReadDir(occupied)
	if err != nil || len(files) != 1 {
		t.Fatalf("temp file is left after a failure: %v, %v", files, err)
	}
}
