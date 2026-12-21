package vault

import (
	"errors"
	"strings"
	"testing"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/secret"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
)

const testPassword = "master"

type testClient struct {
	service *Service
	store   *fakeStore
	keys    *fakeKeys
	cipher  *fakeCipher
	codec   *fakeCodec
}

// newTestClient creates a client that is logged in as gopher
func newTestClient(t *testing.T, server *fakeServer) *testClient {
	t.Helper()
	client := &testClient{store: &fakeStore{}, keys: &fakeKeys{}, cipher: &fakeCipher{}, codec: &fakeCodec{}}
	client.service = NewService(server, client.store, client.keys, client.cipher, client.codec)
	if err := client.service.Login(t.Context(), "gopher", testPassword); err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	return client
}

func (c *testClient) add(t *testing.T, name, text string) record.ID {
	t.Helper()
	id, err := c.service.Add(testPassword, textSecret(name, text))
	if err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	return id
}

func (c *testClient) sync(t *testing.T) SyncResult {
	t.Helper()
	result, err := c.service.Sync(t.Context(), testPassword)
	if err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	return result
}

// texts returns the text of every secret by name
func (c *testClient) texts(t *testing.T) map[string]string {
	t.Helper()
	items, err := c.service.List(testPassword)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	texts := make(map[string]string, len(items))
	for _, item := range items {
		texts[item.Secret.Name] = item.Secret.Text
	}
	return texts
}

func textSecret(name, text string) secret.Secret {
	return secret.Secret{Name: name, Kind: secret.KindText, Text: text}
}

func TestServiceRegister(t *testing.T) {
	server := newFakeServer()
	store := &fakeStore{}
	service := NewService(server, store, &fakeKeys{}, &fakeCipher{}, &fakeCodec{})
	if err := service.Register(t.Context(), " gopher ", testPassword); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if store.state.Login != "gopher" || store.state.Token != "token:gopher:auth:master" || len(store.state.KeyCheck) == 0 {
		t.Fatalf("state = %+v", store.state)
	}
	for _, credentials := range [][2]string{{"", testPassword}, {" ", testPassword}, {"gopher", ""}} {
		if err := service.Register(t.Context(), credentials[0], credentials[1]); !errors.Is(err, user.ErrInvalidInput) {
			t.Fatalf("Register() error = %v", err)
		}
	}
	if err := service.Register(t.Context(), strings.Repeat("g", user.MaxLoginLength+1), testPassword); !errors.Is(err, user.ErrLoginTooLong) {
		t.Fatalf("Register() with a long login error = %v", err)
	}
	server.authErr = user.ErrLoginTaken
	if err := service.Register(t.Context(), "gopher", testPassword); !errors.Is(err, user.ErrLoginTaken) {
		t.Fatalf("Register() error = %v", err)
	}
}

func TestServiceLogin(t *testing.T) {
	server := newFakeServer()
	client := newTestClient(t, server)
	client.add(t, "note", "text")

	if err := client.service.Login(t.Context(), "gopher", testPassword); err != nil {
		t.Fatalf("repeated Login() error = %v", err)
	}
	if len(client.store.state.Entries) != 1 {
		t.Fatalf("entries after login of the same user = %d, want 1", len(client.store.state.Entries))
	}
	if err := client.service.Login(t.Context(), "other", testPassword); !errors.Is(err, ErrUnsyncedChanges) {
		t.Fatalf("Login() of another user error = %v", err)
	}
	client.sync(t)
	if err := client.service.Login(t.Context(), "other", testPassword); err != nil {
		t.Fatalf("Login() of another user error = %v", err)
	}
	if client.store.state.Login != "other" || len(client.store.state.Entries) != 0 || client.store.state.Revision != 0 {
		t.Fatalf("state = %+v", client.store.state)
	}

	server.authErr = user.ErrInvalidCredentials
	if err := client.service.Login(t.Context(), "other", "wrong"); !errors.Is(err, user.ErrInvalidCredentials) {
		t.Fatalf("Login() error = %v", err)
	}
}

func TestServiceAuthorizeFailures(t *testing.T) {
	failure := errors.New("failure")
	tests := []struct {
		name  string
		setup func(client *testClient)
	}{
		{name: "load", setup: func(client *testClient) { client.store.loadErr = failure }},
		{name: "derive", setup: func(client *testClient) { client.keys.err = failure }},
		{name: "seal", setup: func(client *testClient) { client.cipher.sealErr = failure }},
		{name: "save", setup: func(client *testClient) { client.store.saveErr = failure }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := &testClient{store: &fakeStore{}, keys: &fakeKeys{}, cipher: &fakeCipher{}, codec: &fakeCodec{}}
			client.service = NewService(newFakeServer(), client.store, client.keys, client.cipher, client.codec)
			test.setup(client)
			if err := client.service.Login(t.Context(), "gopher", testPassword); !errors.Is(err, failure) {
				t.Fatalf("Login() error = %v", err)
			}
		})
	}
}

func TestServiceSecrets(t *testing.T) {
	client := newTestClient(t, newFakeServer())
	noteID := client.add(t, "note", "text")
	siteID, err := client.service.Add(testPassword, secret.Secret{Name: "site", Metadata: "work", Kind: secret.KindCredentials, Credentials: secret.Credentials{Login: "gopher", Password: "secret"}})
	if err != nil {
		t.Fatalf("Add() error = %v", err)
	}

	items, err := client.service.List(testPassword)
	if err != nil || len(items) != 2 || items[0].ID != noteID || items[1].ID != siteID || items[0].Synced {
		t.Fatalf("List() = %+v, %v", items, err)
	}
	item, err := client.service.Get(testPassword, "site")
	if err != nil || item.ID != siteID || item.Secret.Credentials.Password != "secret" || item.Secret.Metadata != "work" {
		t.Fatalf("Get() by name = %+v, %v", item, err)
	}
	if item, err = client.service.Get(testPassword, noteID.String()); err != nil || item.Secret.Text != "text" {
		t.Fatalf("Get() by id = %+v, %v", item, err)
	}
	if _, err = client.service.Get(testPassword, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get() error = %v", err)
	}
	if _, err = client.service.Get(testPassword, "00000000-0000-4000-8000-000000000000"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get() by unknown id error = %v", err)
	}

	if err = client.service.Update(testPassword, noteID, textSecret("note", "updated")); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if got := client.texts(t)["note"]; got != "updated" {
		t.Fatalf("text after update = %q", got)
	}
	if err = client.service.Update(testPassword, "00000000-0000-4000-8000-000000000000", textSecret("note", "text")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update() error = %v", err)
	}
	if err = client.service.Update(testPassword, noteID, textSecret("", "text")); !errors.Is(err, secret.ErrInvalidName) {
		t.Fatalf("Update() error = %v", err)
	}

	client.add(t, "site", "duplicate name")
	if _, err = client.service.Get(testPassword, "site"); !errors.Is(err, ErrAmbiguousName) {
		t.Fatalf("Get() error = %v", err)
	}
	if err = client.service.Delete(testPassword, "site"); !errors.Is(err, ErrAmbiguousName) {
		t.Fatalf("Delete() error = %v", err)
	}
	if err = client.service.Delete(testPassword, siteID.String()); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if len(client.store.state.Entries) != 2 {
		t.Fatalf("a secret that was never uploaded must be removed: %+v", client.store.state.Entries)
	}
}

func TestServiceAddValidation(t *testing.T) {
	client := newTestClient(t, newFakeServer())
	tests := []struct {
		name    string
		secret  secret.Secret
		wantErr error
	}{
		{name: "empty name", secret: textSecret("", "text"), wantErr: secret.ErrInvalidName},
		{name: "empty text", secret: textSecret("note", ""), wantErr: secret.ErrEmptyData},
		{name: "invalid card", secret: secret.Secret{Name: "card", Kind: secret.KindCard, Card: secret.Card{Number: "1"}}, wantErr: secret.ErrInvalidCardNumber},
		{name: "too large", secret: secret.Secret{Name: "file", Kind: secret.KindBinary, Binary: secret.Binary{Content: make([]byte, record.MaxPayloadSize)}}, wantErr: record.ErrPayloadTooLarge},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := client.service.Add(testPassword, test.secret); !errors.Is(err, test.wantErr) {
				t.Fatalf("Add() error = %v, want %v", err, test.wantErr)
			}
		})
	}
	if len(client.store.state.Entries) != 0 {
		t.Fatalf("invalid secrets are stored: %+v", client.store.state.Entries)
	}
}

func TestServiceUnlock(t *testing.T) {
	server := newFakeServer()
	client := newTestClient(t, server)
	client.add(t, "note", "text")

	if _, err := client.service.List("wrong"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("List() error = %v", err)
	}
	if _, err := client.service.List(""); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("List() error = %v", err)
	}
	calls := []func(password string) error{
		func(password string) error {
			_, err := client.service.Add(password, textSecret("note", "text"))
			return err
		},
		func(password string) error { _, err := client.service.Get(password, "note"); return err },
		func(password string) error { return client.service.Update(password, "id", textSecret("note", "text")) },
		func(password string) error { return client.service.Delete(password, "note") },
		func(password string) error { _, err := client.service.Sync(t.Context(), password); return err },
	}
	for _, call := range calls {
		if err := call("wrong"); !errors.Is(err, ErrInvalidPassword) {
			t.Fatalf("error = %v, want %v", err, ErrInvalidPassword)
		}
	}

	fresh := NewService(server, &fakeStore{}, &fakeKeys{}, &fakeCipher{}, &fakeCodec{})
	if _, err := fresh.List(testPassword); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("List() error = %v", err)
	}
}

func TestServiceRemembersKeys(t *testing.T) {
	client := newTestClient(t, newFakeServer())
	client.add(t, "note", "text")
	if _, err := client.service.List(testPassword); err != nil {
		t.Fatal(err)
	}
	if client.keys.calls != 1 {
		t.Fatalf("Derive() calls = %d, want 1", client.keys.calls)
	}
	if _, err := client.service.List("wrong"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("List() error = %v", err)
	}
	if client.keys.calls != 2 {
		t.Fatalf("Derive() calls = %d, want 2", client.keys.calls)
	}
}

func TestServiceFailures(t *testing.T) {
	failure := errors.New("failure")
	tests := []struct {
		name  string
		setup func(client *testClient)
		call  func(client *testClient) error
	}{
		{name: "load", setup: func(client *testClient) { client.store.loadErr = failure }, call: func(client *testClient) error { _, err := client.service.List(testPassword); return err }},
		{name: "derive", setup: func(client *testClient) { client.keys.err = failure; client.service.cache = unlocked{} }, call: func(client *testClient) error { _, err := client.service.List(testPassword); return err }},
		{name: "new id", setup: func(client *testClient) { client.service.newID = func() (record.ID, error) { return "", failure } }, call: func(client *testClient) error {
			_, err := client.service.Add(testPassword, textSecret("note", "text"))
			return err
		}},
		{name: "encode", setup: func(client *testClient) { client.codec.encodeErr = failure }, call: func(client *testClient) error {
			_, err := client.service.Add(testPassword, textSecret("note", "text"))
			return err
		}},
		{name: "seal", setup: func(client *testClient) { client.cipher.sealErr = failure }, call: func(client *testClient) error {
			_, err := client.service.Add(testPassword, textSecret("note", "text"))
			return err
		}},
		{name: "save", setup: func(client *testClient) { client.store.saveErr = failure }, call: func(client *testClient) error {
			_, err := client.service.Add(testPassword, textSecret("note", "text"))
			return err
		}},
		{name: "decode in list", setup: func(client *testClient) { client.codec.decodeErr = failure }, call: func(client *testClient) error { _, err := client.service.List(testPassword); return err }},
		{name: "decode in get", setup: func(client *testClient) { client.codec.decodeErr = failure }, call: func(client *testClient) error { _, err := client.service.Get(testPassword, "existing"); return err }},
		{name: "decode in delete", setup: func(client *testClient) { client.codec.decodeErr = failure }, call: func(client *testClient) error { return client.service.Delete(testPassword, "existing") }},
		{name: "logout load", setup: func(client *testClient) { client.store.loadErr = failure }, call: func(client *testClient) error { return client.service.Logout(true) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, newFakeServer())
			client.add(t, "existing", "text")
			test.setup(client)
			if err := test.call(client); !errors.Is(err, failure) {
				t.Fatalf("error = %v, want %v", err, failure)
			}
		})
	}
}

func TestServiceRejectsForeignPayload(t *testing.T) {
	client := newTestClient(t, newFakeServer())
	firstID := client.add(t, "first", "text")
	secondID := client.add(t, "second", "text")
	// A payload moved to another record must not be decrypted
	state := client.store.state
	state.Entries[indexOf(state.Entries, secondID)].Payload = state.Entries[indexOf(state.Entries, firstID)].Payload
	if _, err := client.service.List(testPassword); err == nil {
		t.Fatal("List() error = nil")
	}
}

func TestServiceLogout(t *testing.T) {
	client := newTestClient(t, newFakeServer())
	client.add(t, "note", "text")
	if err := client.service.Logout(false); !errors.Is(err, ErrUnsyncedChanges) {
		t.Fatalf("Logout() error = %v", err)
	}
	if client.store.state.Login == "" {
		t.Fatal("vault is removed with unsynced changes")
	}
	if err := client.service.Logout(true); err != nil || client.store.state.Login != "" {
		t.Fatalf("forced Logout() error = %v, state %+v", err, client.store.state)
	}

	client = newTestClient(t, newFakeServer())
	client.add(t, "note", "text")
	client.sync(t)
	if err := client.service.Logout(false); err != nil || client.store.state.Login != "" {
		t.Fatalf("Logout() error = %v, state %+v", err, client.store.state)
	}
	if client.service.cache.keys.Encryption != nil {
		t.Fatal("keys are kept after logout")
	}
}
