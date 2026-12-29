package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/GLEZH/GophKeeper/internal/buildinfo"
	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/secret"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
	"github.com/GLEZH/GophKeeper/internal/usecase/vault"
)

const (
	noteID = record.ID("3f2c1d0e-9a4b-4c6d-8e7f-0123456789ab")
	siteID = record.ID("7b1e4c2a-5d3f-4a6b-9c8d-ba9876543210")
	fileID = record.ID("00000000-0000-4000-8000-000000000001")
	cardID = record.ID("00000000-0000-4000-8000-000000000002")
)

type fakeVault struct {
	items      []vault.Item
	err        error
	updateErr  error
	syncResult vault.SyncResult
	login      string
	passwords  []string
	force      bool
	added      secret.Secret
	updated    secret.Secret
	updatedID  record.ID
	deleted    string
}

func (f *fakeVault) Register(_ context.Context, login, password string) error {
	f.login, f.passwords = login, append(f.passwords, password)
	return f.err
}

func (f *fakeVault) Login(_ context.Context, login, password string) error {
	f.login, f.passwords = login, append(f.passwords, password)
	return f.err
}

func (f *fakeVault) Logout(force bool) error {
	f.force = force
	return f.err
}

func (f *fakeVault) Add(password string, value secret.Secret) (record.ID, error) {
	f.added, f.passwords = value, append(f.passwords, password)
	return noteID, f.err
}

func (f *fakeVault) List(password string) ([]vault.Item, error) {
	f.passwords = append(f.passwords, password)
	return f.items, f.err
}

func (f *fakeVault) Get(password, reference string) (vault.Item, error) {
	f.passwords = append(f.passwords, password)
	if f.err != nil {
		return vault.Item{}, f.err
	}
	for _, item := range f.items {
		if item.ID.String() == reference || item.Secret.Name == reference {
			return item, nil
		}
	}
	return vault.Item{}, vault.ErrNotFound
}

func (f *fakeVault) Update(_ string, id record.ID, value secret.Secret) error {
	f.updatedID, f.updated = id, value
	return f.updateErr
}

func (f *fakeVault) Delete(password, reference string) error {
	f.deleted, f.passwords = reference, append(f.passwords, password)
	return f.err
}

func (f *fakeVault) Sync(_ context.Context, password string) (vault.SyncResult, error) {
	f.passwords = append(f.passwords, password)
	return f.syncResult, f.err
}

// fakePrompt gives the prepared answers in order
type fakePrompt struct {
	answers []string
	labels  []string
}

func (f *fakePrompt) next(label string) (string, error) {
	f.labels = append(f.labels, label)
	if len(f.answers) == 0 {
		return "", errors.New("unexpected question " + label)
	}
	answer := f.answers[0]
	f.answers = f.answers[1:]
	return answer, nil
}

func (f *fakePrompt) Line(_ context.Context, label string) (string, error)   { return f.next(label) }
func (f *fakePrompt) Secret(_ context.Context, label string) (string, error) { return f.next(label) }

func testItems() []vault.Item {
	return []vault.Item{
		{ID: noteID, Synced: true, Secret: secret.Secret{Name: "note", Metadata: "codes:\n1 2", Kind: secret.KindText, Text: "text"}},
		{ID: siteID, Secret: secret.Secret{Name: "site", Kind: secret.KindCredentials, Credentials: secret.Credentials{Login: "gopher", Password: "secret"}}},
		{ID: fileID, Synced: true, Secret: secret.Secret{Name: "key", Kind: secret.KindBinary, Binary: secret.Binary{Filename: "id_rsa", Content: []byte{0, 1, 2}}}},
		{ID: cardID, Synced: true, Secret: secret.Secret{Name: "card", Metadata: "bank", Kind: secret.KindCard, Card: secret.Card{Number: "4111111111111111", Holder: "GOPHER", Expiry: "12/30", CVV: "123"}}},
	}
}

// run executes a command with the master password taken from the environment
func run(t *testing.T, service *fakeVault, prompt *fakePrompt, args ...string) (string, error) {
	t.Helper()
	return runWithPassword(t, "master", service, prompt, args...)
}

func runWithPassword(t *testing.T, password string, service *fakeVault, prompt *fakePrompt, args ...string) (string, error) {
	t.Helper()
	var output bytes.Buffer
	build := buildinfo.Info{Version: "v1.0.0", Date: "2026-12-16T10:00:00Z", Commit: "abc1234"}
	err := New(service, prompt, &output, build, password).Run(t.Context(), args)
	return output.String(), err
}

func TestUsageAndVersion(t *testing.T) {
	for _, args := range [][]string{nil, {"help"}} {
		output, err := run(t, &fakeVault{}, &fakePrompt{}, args...)
		if err != nil || !strings.Contains(output, "Usage:") || !strings.Contains(output, "register") {
			t.Fatalf("Run(%v) = %q, %v", args, output, err)
		}
	}
	output, err := run(t, &fakeVault{}, &fakePrompt{}, "version")
	want := "Build version: v1.0.0\nBuild date: 2026-12-16T10:00:00Z\nBuild commit: abc1234\n"
	if err != nil || output != want {
		t.Fatalf("version = %q, %v, want %q", output, err, want)
	}
	var empty bytes.Buffer
	if err = New(&fakeVault{}, &fakePrompt{}, &empty, buildinfo.Info{}, "").Run(t.Context(), []string{"version"}); err != nil {
		t.Fatal(err)
	}
	if want = "Build version: N/A\nBuild date: N/A\nBuild commit: N/A\n"; empty.String() != want {
		t.Fatalf("version = %q, want %q", empty.String(), want)
	}
	if _, err = run(t, &fakeVault{}, &fakePrompt{}, "unknown"); err == nil {
		t.Fatal("unknown command error = nil")
	}
}

func TestCommandHelp(t *testing.T) {
	for _, command := range []string{"register", "login", "logout", "sync", "add", "list", "get", "edit", "delete"} {
		service := &fakeVault{}
		output, err := run(t, service, &fakePrompt{}, command, "-h")
		if err != nil || !strings.Contains(output, "Flags of "+command) {
			t.Fatalf("%s -h = %q, %v", command, output, err)
		}
		if len(service.passwords) != 0 {
			t.Fatalf("%s -h calls the vault", command)
		}
		if _, err = run(t, &fakeVault{}, &fakePrompt{}, command, "-unknown"); err == nil {
			t.Fatalf("%s with an unknown flag error = nil", command)
		}
	}
}

func TestRegister(t *testing.T) {
	service, prompt := &fakeVault{}, &fakePrompt{answers: []string{"gopher", "master", "master"}}
	output, err := runWithPassword(t, "", service, prompt, "register")
	if err != nil || !strings.Contains(output, "Registered as gopher") || !strings.Contains(output, "cannot be restored") {
		t.Fatalf("register = %q, %v", output, err)
	}
	if service.login != "gopher" || !reflect.DeepEqual(service.passwords, []string{"master"}) {
		t.Fatalf("Register() arguments = %q, %v", service.login, service.passwords)
	}
	if want := []string{"Login: ", "Master password: ", "Repeat master password: "}; !reflect.DeepEqual(prompt.labels, want) {
		t.Fatalf("questions = %v, want %v", prompt.labels, want)
	}

	service, prompt = &fakeVault{}, &fakePrompt{}
	if _, err = run(t, service, prompt, "register", "-l", "gopher"); err != nil || len(prompt.labels) != 0 || service.passwords[0] != "master" {
		t.Fatalf("register with a flag and an environment password: %v, questions %v", err, prompt.labels)
	}

	tests := []struct {
		name    string
		answers []string
		err     error
	}{
		{name: "passwords differ", answers: []string{"gopher", "master", "other"}},
		{name: "no login", answers: nil},
		{name: "no password", answers: []string{"gopher"}},
		{name: "no repeated password", answers: []string{"gopher", "master"}},
		{name: "login taken", answers: []string{"gopher", "master", "master"}, err: user.ErrLoginTaken},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := &fakeVault{err: test.err}
			if _, err := runWithPassword(t, "", service, &fakePrompt{answers: test.answers}, "register"); err == nil {
				t.Fatal("register error = nil")
			}
			if test.err == nil && len(service.passwords) != 0 {
				t.Fatal("vault is called after a failed question")
			}
		})
	}
}

func TestLoginLogoutSync(t *testing.T) {
	service, prompt := &fakeVault{}, &fakePrompt{answers: []string{"gopher", "master"}}
	output, err := runWithPassword(t, "", service, prompt, "login")
	if err != nil || !strings.Contains(output, "Logged in as gopher") || service.login != "gopher" || service.passwords[0] != "master" {
		t.Fatalf("login = %q, %v", output, err)
	}
	if _, err = runWithPassword(t, "", &fakeVault{}, &fakePrompt{}, "login"); err == nil {
		t.Fatal("login without answers error = nil")
	}
	if _, err = runWithPassword(t, "", &fakeVault{}, &fakePrompt{answers: []string{"gopher"}}, "login"); err == nil {
		t.Fatal("login without a password error = nil")
	}
	if _, err = run(t, &fakeVault{err: user.ErrInvalidCredentials}, &fakePrompt{}, "login", "-l", "gopher"); !errors.Is(err, user.ErrInvalidCredentials) {
		t.Fatalf("login error = %v", err)
	}

	service = &fakeVault{}
	if output, err = run(t, service, &fakePrompt{}, "logout", "-force"); err != nil || !service.force || !strings.Contains(output, "Logged out") {
		t.Fatalf("logout = %q, %v", output, err)
	}
	if _, err = run(t, &fakeVault{err: vault.ErrUnsyncedChanges}, &fakePrompt{}, "logout"); !errors.Is(err, vault.ErrUnsyncedChanges) {
		t.Fatalf("logout error = %v", err)
	}

	service = &fakeVault{syncResult: vault.SyncResult{Pulled: 2, Pushed: 3}}
	if output, err = run(t, service, &fakePrompt{}, "sync"); err != nil || output != "Synchronized: 2 received, 3 sent\n" {
		t.Fatalf("sync = %q, %v", output, err)
	}
	service = &fakeVault{syncResult: vault.SyncResult{Conflicts: 1, Pending: 2}}
	if output, err = run(t, service, &fakePrompt{}, "sync"); err != nil || !strings.Contains(output, "Conflicts: 1") || !strings.Contains(output, "Not sent: 2") {
		t.Fatalf("sync with a conflict = %q, %v", output, err)
	}
	_, err = run(t, &fakeVault{err: user.ErrUnauthenticated}, &fakePrompt{}, "sync")
	if !errors.Is(err, user.ErrUnauthenticated) || !strings.Contains(err.Error(), "gophkeeper login") {
		t.Fatalf("sync error = %v", err)
	}
	if _, err = run(t, &fakeVault{err: errors.New("failure")}, &fakePrompt{}, "sync"); err == nil {
		t.Fatal("sync error = nil")
	}
	if _, err = runWithPassword(t, "", &fakeVault{}, &fakePrompt{}, "sync"); err == nil {
		t.Fatal("sync without a password error = nil")
	}
}

func TestAdd(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "data.bin")
	if err := os.WriteFile(file, []byte{0, 1, 2}, 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		args    []string
		answers []string
		want    secret.Secret
		labels  []string
	}{
		{
			name: "login with flags", args: []string{"login", "-name", "site", "-meta", "work", "-login", "gopher"}, answers: []string{"secret"},
			want:   secret.Secret{Name: "site", Metadata: "work", Kind: secret.KindCredentials, Credentials: secret.Credentials{Login: "gopher", Password: "secret"}},
			labels: []string{"Password: "},
		},
		{
			name: "login with questions", args: []string{"login"}, answers: []string{"site", "gopher", "secret"},
			want:   secret.Secret{Name: "site", Kind: secret.KindCredentials, Credentials: secret.Credentials{Login: "gopher", Password: "secret"}},
			labels: []string{"Name: ", "Login: ", "Password: "},
		},
		{
			name: "text with a flag", args: []string{"text", "-name", "note", "-text", "some text"},
			want: secret.Secret{Name: "note", Kind: secret.KindText, Text: "some text"},
		},
		{
			name: "text from a file", args: []string{"text", "-name", "note", "-file", file},
			want: secret.Secret{Name: "note", Kind: secret.KindText, Text: "\x00\x01\x02"},
		},
		{
			name: "text with a question", args: []string{"text", "-name", "note"}, answers: []string{"some text"},
			want: secret.Secret{Name: "note", Kind: secret.KindText, Text: "some text"}, labels: []string{"Text: "},
		},
		{
			name: "binary", args: []string{"binary", "-name", "key", "-file", file},
			want: secret.Secret{Name: "key", Kind: secret.KindBinary, Binary: secret.Binary{Filename: "data.bin", Content: []byte{0, 1, 2}}},
		},
		{
			name: "card with flags", args: []string{"card", "-name", "card", "-holder", "GOPHER", "-expiry", "12/30"}, answers: []string{"4111 1111 1111 1111", "123"},
			want:   secret.Secret{Name: "card", Kind: secret.KindCard, Card: secret.Card{Number: "4111111111111111", Holder: "GOPHER", Expiry: "12/30", CVV: "123"}},
			labels: []string{"Card number: ", "CVV: "},
		},
		{
			name: "card with questions", args: []string{"card", "-name", "card"}, answers: []string{"4111-1111-1111-1111", "GOPHER", "12/30", ""},
			want:   secret.Secret{Name: "card", Kind: secret.KindCard, Card: secret.Card{Number: "4111111111111111", Holder: "GOPHER", Expiry: "12/30"}},
			labels: []string{"Card number: ", "Holder: ", "Expiry (MM/YY): ", "CVV: "},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service, prompt := &fakeVault{}, &fakePrompt{answers: test.answers}
			output, err := run(t, service, prompt, append([]string{"add"}, test.args...)...)
			if err != nil || !strings.Contains(output, "Added "+test.want.Name+" ("+noteID.String()+")") {
				t.Fatalf("add = %q, %v", output, err)
			}
			if !reflect.DeepEqual(service.added, test.want) {
				t.Fatalf("added secret = %+v, want %+v", service.added, test.want)
			}
			if !reflect.DeepEqual(prompt.labels, test.labels) {
				t.Fatalf("questions = %v, want %v", prompt.labels, test.labels)
			}
		})
	}
}

func TestAddErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	large := filepath.Join(t.TempDir(), "large.bin")
	if err := os.WriteFile(large, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(large, maxFileSize+1); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		args    []string
		answers []string
		err     error
	}{
		{name: "no kind"},
		{name: "unknown kind", args: []string{"otp"}},
		{name: "extra argument", args: []string{"text", "-name", "note", "-text", "text", "extra"}},
		{name: "flag of another kind", args: []string{"text", "-name", "note", "-login", "gopher"}},
		{name: "password flag", args: []string{"login", "-name", "site", "-password", "secret"}},
		{name: "card number flag", args: []string{"card", "-name", "card", "-number", "4111111111111111"}},
		{name: "cvv flag", args: []string{"card", "-name", "card", "-cvv", "123"}},
		{name: "too large file", args: []string{"binary", "-name", "key", "-file", large}},
		{name: "text and file", args: []string{"text", "-name", "note", "-text", "text", "-file", missing}},
		{name: "missing file", args: []string{"binary", "-name", "key", "-file", missing}},
		{name: "binary without a file", args: []string{"binary", "-name", "key"}},
		{name: "invalid card number answer", args: []string{"card", "-name", "card"}, answers: []string{"1"}},
		{name: "invalid card expiry", args: []string{"card", "-name", "card", "-holder", "GOPHER", "-expiry", "2030"}, answers: []string{"4111111111111111", "123"}},
		{name: "empty name", args: []string{"text", "-name", "", "-text", "text"}},
		{name: "no name answer", args: []string{"text", "-text", "text"}},
		{name: "no login answer", args: []string{"login", "-name", "site"}},
		{name: "no password answer", args: []string{"login", "-name", "site", "-login", "gopher"}},
		{name: "no text answer", args: []string{"text", "-name", "note"}},
		{name: "no card number answer", args: []string{"card", "-name", "card"}},
		{name: "no holder answer", args: []string{"card", "-name", "card"}, answers: []string{"4111111111111111"}},
		{name: "no expiry answer", args: []string{"card", "-name", "card", "-holder", "GOPHER"}, answers: []string{"4111111111111111"}},
		{name: "no cvv answer", args: []string{"card", "-name", "card", "-holder", "GOPHER", "-expiry", "12/30"}, answers: []string{"4111111111111111"}},
		{name: "vault failure", args: []string{"text", "-name", "note", "-text", "text"}, err: vault.ErrNotLoggedIn},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := &fakeVault{err: test.err}
			if _, err := run(t, service, &fakePrompt{answers: test.answers}, append([]string{"add"}, test.args...)...); err == nil {
				t.Fatal("add error = nil")
			}
			if test.err == nil && len(service.passwords) != 0 {
				t.Fatal("vault is called with invalid input")
			}
		})
	}
	if _, err := runWithPassword(t, "", &fakeVault{}, &fakePrompt{}, "add", "text", "-name", "note", "-text", "text"); err == nil {
		t.Fatal("add without a master password error = nil")
	}
}

func TestList(t *testing.T) {
	output, err := run(t, &fakeVault{items: testItems()}, &fakePrompt{}, "list")
	if err != nil {
		t.Fatalf("list error = %v", err)
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) != 5 || !strings.HasPrefix(lines[0], "ID") {
		t.Fatalf("list = %q", output)
	}
	if fields := strings.Fields(lines[1]); !reflect.DeepEqual(fields, []string{noteID.String(), "text", "note", "yes", "codes:", "1", "2"}) {
		t.Fatalf("list row = %v", fields)
	}
	if fields := strings.Fields(lines[2]); !reflect.DeepEqual(fields, []string{siteID.String(), "login", "site", "no"}) {
		t.Fatalf("list row = %v", fields)
	}
	if strings.Contains(output, "secret") || strings.Contains(output, "4111") {
		t.Fatalf("list shows secret data: %q", output)
	}

	if output, err = run(t, &fakeVault{}, &fakePrompt{}, "list"); err != nil || output != "No secrets\n" {
		t.Fatalf("empty list = %q, %v", output, err)
	}
	if _, err = run(t, &fakeVault{err: vault.ErrInvalidPassword}, &fakePrompt{}, "list"); !errors.Is(err, vault.ErrInvalidPassword) {
		t.Fatalf("list error = %v", err)
	}
	if _, err = runWithPassword(t, "", &fakeVault{}, &fakePrompt{}, "list"); err == nil {
		t.Fatal("list without a master password error = nil")
	}
}

func TestGet(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "text by name", args: []string{"note"}, want: "ID: " + noteID.String() + "\nName: note\nKind: text\nSynced: yes\nMetadata: codes:\n1 2\nText: text\n"},
		{name: "login by id", args: []string{siteID.String()}, want: "ID: " + siteID.String() + "\nName: site\nKind: login\nSynced: no\nLogin: gopher\nPassword: secret\n"},
		{name: "card", args: []string{"card"}, want: "ID: " + cardID.String() + "\nName: card\nKind: card\nSynced: yes\nMetadata: bank\nNumber: 4111111111111111\nHolder: GOPHER\nExpiry: 12/30\nCVV: 123\n"},
		{name: "binary", args: []string{"key"}, want: "ID: " + fileID.String() + "\nName: key\nKind: binary\nSynced: yes\nFilename: id_rsa\nSize: 3 bytes\nUse -o <file> to save the data\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			output, err := run(t, &fakeVault{items: testItems()}, &fakePrompt{}, append([]string{"get"}, test.args...)...)
			if err != nil || output != test.want {
				t.Fatalf("get = %q, %v, want %q", output, err, test.want)
			}
		})
	}

	for _, args := range [][]string{{"get", "key", "-o"}, {"get", "-o"}} {
		target := filepath.Join(t.TempDir(), "saved")
		if args[1] == "key" {
			args = append(args, target)
		} else {
			args = append(args, target, "key")
		}
		output, err := run(t, &fakeVault{items: testItems()}, &fakePrompt{}, args...)
		if err != nil || !strings.Contains(output, "Saved to "+target) {
			t.Fatalf("%v = %q, %v", args, output, err)
		}
		content, err := os.ReadFile(target)
		if err != nil || !bytes.Equal(content, []byte{0, 1, 2}) {
			t.Fatalf("saved file = %v, %v", content, err)
		}
	}
}

func TestGetReplacesFilePermissions(t *testing.T) {
	target := filepath.Join(t.TempDir(), "saved")
	if err := os.WriteFile(target, []byte("old content"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, &fakeVault{items: testItems()}, &fakePrompt{}, "get", "key", "-o", target); err != nil {
		t.Fatalf("get error = %v", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); runtime.GOOS != "windows" && mode != outputFileMode {
		t.Fatalf("saved file mode = %o, want %o", mode, outputFileMode)
	}
	if content, err := os.ReadFile(target); err != nil || !bytes.Equal(content, []byte{0, 1, 2}) {
		t.Fatalf("saved file = %v, %v", content, err)
	}
	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil || len(entries) != 1 {
		t.Fatalf("directory has temporary files left: %v, %v", entries, err)
	}
}

func TestGetErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		err  error
	}{
		{name: "no name"},
		{name: "two names", args: []string{"note", "site"}},
		{name: "two names after flags", args: []string{"-o", "file", "note", "site"}},
		{name: "not found", args: []string{"missing"}},
		{name: "output for text", args: []string{"note", "-o", "file"}},
		{name: "output to a missing directory", args: []string{"key", "-o", filepath.Join(t.TempDir(), "missing", "file")}},
		{name: "vault failure", args: []string{"note"}, err: vault.ErrInvalidPassword},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := &fakeVault{items: testItems(), err: test.err}
			if _, err := run(t, service, &fakePrompt{}, append([]string{"get"}, test.args...)...); err == nil {
				t.Fatal("get error = nil")
			}
		})
	}
	if _, err := runWithPassword(t, "", &fakeVault{items: testItems()}, &fakePrompt{}, "get", "note"); err == nil {
		t.Fatal("get without a master password error = nil")
	}
}

func TestEdit(t *testing.T) {
	service := &fakeVault{items: testItems()}
	prompt := &fakePrompt{answers: []string{"changed"}}
	output, err := run(t, service, prompt, "edit", "site", "-password", "-meta", "home")
	if err != nil || !strings.Contains(output, "Updated site") {
		t.Fatalf("edit = %q, %v", output, err)
	}
	want := secret.Secret{Name: "site", Metadata: "home", Kind: secret.KindCredentials, Credentials: secret.Credentials{Login: "gopher", Password: "changed"}}
	if service.updatedID != siteID || !reflect.DeepEqual(service.updated, want) {
		t.Fatalf("updated secret = %s %+v, want %+v", service.updatedID, service.updated, want)
	}
	if !reflect.DeepEqual(prompt.labels, []string{"Password: "}) {
		t.Fatalf("questions = %v", prompt.labels)
	}

	service = &fakeVault{items: testItems()}
	if _, err = run(t, service, &fakePrompt{answers: []string{"5555555555554444"}}, "edit", "-name", "renamed", "-number", cardID.String()); err != nil {
		t.Fatalf("edit error = %v", err)
	}
	if service.updated.Name != "renamed" || service.updated.Card.Number != "5555555555554444" || service.updated.Card.CVV != "123" {
		t.Fatalf("updated secret = %+v", service.updated)
	}
	service = &fakeVault{items: testItems()}
	if _, err = run(t, service, &fakePrompt{answers: []string{"999"}}, "edit", "card", "-cvv"); err != nil || service.updated.Card.CVV != "999" {
		t.Fatalf("edit cvv = %+v, %v", service.updated, err)
	}

	tests := []struct {
		name      string
		args      []string
		answers   []string
		err       error
		updateErr error
	}{
		{name: "no name", args: []string{"-text", "text"}},
		{name: "no flags", args: []string{"note"}},
		{name: "flag of another kind", args: []string{"note", "-password"}},
		{name: "password value in arguments", args: []string{"site", "-password", "secret"}},
		{name: "invalid card number", args: []string{"card", "-number"}, answers: []string{"1"}},
		{name: "no password answer", args: []string{"site", "-password"}},
		{name: "no card number answer", args: []string{"card", "-number"}},
		{name: "no cvv answer", args: []string{"card", "-cvv"}},
		{name: "not found", args: []string{"missing", "-text", "text"}},
		{name: "vault failure", args: []string{"note", "-text", "text"}, err: vault.ErrInvalidPassword},
		{name: "update failure", args: []string{"note", "-text", ""}, updateErr: secret.ErrEmptyData},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := &fakeVault{items: testItems(), err: test.err, updateErr: test.updateErr}
			if _, err := run(t, service, &fakePrompt{answers: test.answers}, append([]string{"edit"}, test.args...)...); err == nil {
				t.Fatal("edit error = nil")
			}
		})
	}
	if _, err = runWithPassword(t, "", &fakeVault{items: testItems()}, &fakePrompt{}, "edit", "note", "-text", "text"); err == nil {
		t.Fatal("edit without a master password error = nil")
	}
}

func TestDelete(t *testing.T) {
	service := &fakeVault{}
	output, err := run(t, service, &fakePrompt{}, "delete", "note")
	if err != nil || service.deleted != "note" || !strings.Contains(output, "Deleted note") {
		t.Fatalf("delete = %q, %v", output, err)
	}
	if _, err = run(t, &fakeVault{}, &fakePrompt{}, "delete"); err == nil {
		t.Fatal("delete without a name error = nil")
	}
	if _, err = run(t, &fakeVault{err: vault.ErrNotFound}, &fakePrompt{}, "delete", "missing"); !errors.Is(err, vault.ErrNotFound) {
		t.Fatalf("delete error = %v", err)
	}
	if _, err = runWithPassword(t, "", &fakeVault{}, &fakePrompt{}, "delete", "note"); err == nil {
		t.Fatal("delete without a master password error = nil")
	}
}

func TestMasterPasswordQuestion(t *testing.T) {
	service, prompt := &fakeVault{items: testItems()}, &fakePrompt{answers: []string{"asked"}}
	if _, err := runWithPassword(t, "", service, prompt, "list"); err != nil {
		t.Fatalf("list error = %v", err)
	}
	if !reflect.DeepEqual(prompt.labels, []string{"Master password: "}) || service.passwords[0] != "asked" {
		t.Fatalf("questions = %v, passwords = %v", prompt.labels, service.passwords)
	}
}
