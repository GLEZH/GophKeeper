package client

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	pb "github.com/GLEZH/GophKeeper/api"
	"github.com/GLEZH/GophKeeper/internal/buildinfo"
	"github.com/GLEZH/GophKeeper/internal/config"
	grpcapi "github.com/GLEZH/GophKeeper/internal/presenter/grpc"
	"github.com/GLEZH/GophKeeper/internal/tlstest"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// memoryKeeper is a KeeperService that keeps the records of one user in memory
type memoryKeeper struct {
	pb.UnimplementedKeeperServiceServer
	mu       sync.Mutex
	password string
	records  map[string]*pb.Record
	revision int64
}

func (k *memoryKeeper) Register(_ context.Context, request *pb.RegisterRequest) (*pb.AuthResponse, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.password != "" {
		return nil, status.Error(codes.AlreadyExists, "login already taken")
	}
	k.password = request.GetPassword()
	return pb.AuthResponse_builder{Token: "token"}.Build(), nil
}

func (k *memoryKeeper) Login(_ context.Context, request *pb.LoginRequest) (*pb.AuthResponse, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.password == "" || request.GetPassword() != k.password {
		return nil, status.Error(codes.Unauthenticated, "invalid credentials")
	}
	return pb.AuthResponse_builder{Token: "token"}.Build(), nil
}

func (k *memoryKeeper) SaveRecord(_ context.Context, request *pb.SaveRecordRequest) (*pb.RecordInfo, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	current, ok := k.records[request.GetId()]
	if ok && (current.GetInfo().GetDeleted() || current.GetInfo().GetVersion() != request.GetVersion()) {
		return nil, status.Error(codes.Aborted, "record version conflict")
	}
	return k.store(request.GetId(), request.GetPayload(), current.GetInfo().GetVersion()+1, false), nil
}

func (k *memoryKeeper) DeleteRecord(_ context.Context, request *pb.DeleteRecordRequest) (*pb.RecordInfo, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	current, ok := k.records[request.GetId()]
	if !ok {
		return nil, status.Error(codes.NotFound, "record not found")
	}
	return k.store(request.GetId(), nil, current.GetInfo().GetVersion()+1, true), nil
}

func (k *memoryKeeper) GetRecord(_ context.Context, request *pb.GetRecordRequest) (*pb.Record, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	found, ok := k.records[request.GetId()]
	if !ok {
		return nil, status.Error(codes.NotFound, "record not found")
	}
	return found, nil
}

func (k *memoryKeeper) ListChanges(_ context.Context, request *pb.ListChangesRequest) (*pb.ListChangesResponse, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	var items []*pb.RecordInfo
	for _, item := range k.records {
		if item.GetInfo().GetRevision() > request.GetSince() {
			items = append(items, item.GetInfo())
		}
	}
	return pb.ListChangesResponse_builder{Records: items, Revision: k.revision}.Build(), nil
}

func (k *memoryKeeper) store(id string, payload []byte, version int64, deleted bool) *pb.RecordInfo {
	k.revision++
	info := pb.RecordInfo_builder{Id: id, Version: version, Revision: k.revision, Deleted: deleted, UpdatedAt: timestamppb.Now()}.Build()
	k.records[id] = pb.Record_builder{Info: info, Payload: payload}.Build()
	return info
}

// startKeeper serves the in-memory keeper over TLS and returns its address with the trusted certificate file
func startKeeper(t *testing.T) (string, string) {
	t.Helper()
	certFile, keyFile := tlstest.Files(t)
	transport, err := grpcapi.TransportCredentials(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer(grpc.Creds(transport))
	pb.RegisterKeeperServiceServer(server, &memoryKeeper{records: map[string]*pb.Record{}})
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	return listener.Addr().String(), certFile
}

// device is one installation of the client with its own vault directory
type device struct {
	t   *testing.T
	cfg *config.Client
}

func (d device) run(args ...string) (string, error) {
	d.t.Helper()
	return d.answer("", args...)
}

// answer runs a command that reads the given answers from its input, one per line
func (d device) answer(answers string, args ...string) (string, error) {
	d.t.Helper()
	path := filepath.Join(d.t.TempDir(), "input")
	if err := os.WriteFile(path, []byte(answers), 0o600); err != nil {
		d.t.Fatal(err)
	}
	input, err := os.Open(path)
	if err != nil {
		d.t.Fatal(err)
	}
	defer input.Close()
	var output, prompts bytes.Buffer
	application := New(d.cfg, buildinfo.Info{Version: "test"}, input, &output, &prompts)
	defer application.Close()
	err = application.Run(d.t.Context(), args)
	return output.String(), err
}

func (d device) mustRun(args ...string) string {
	d.t.Helper()
	return d.mustAnswer("", args...)
}

func (d device) mustAnswer(answers string, args ...string) string {
	d.t.Helper()
	output, err := d.answer(answers, args...)
	if err != nil {
		d.t.Fatalf("gophkeeper %s: %v", strings.Join(args, " "), err)
	}
	return output
}

func TestApp(t *testing.T) {
	address, certFile := startKeeper(t)
	newDevice := func() device {
		return device{t: t, cfg: &config.Client{ServerAddress: address, DataDir: filepath.Join(t.TempDir(), "vault"), CAFile: certFile, Password: "master password"}}
	}
	laptop, phone := newDevice(), newDevice()

	if output := laptop.mustRun("version"); !strings.Contains(output, "Build version: test") {
		t.Fatalf("version = %q", output)
	}
	if _, err := laptop.run("list"); err == nil {
		t.Fatal("list before login error = nil")
	}

	laptop.mustRun("register", "-l", "gopher")
	file := filepath.Join(t.TempDir(), "key.bin")
	if err := os.WriteFile(file, []byte{0, 1, 2, 255}, 0o600); err != nil {
		t.Fatal(err)
	}
	laptop.mustAnswer("secret\n", "add", "login", "-name", "site", "-meta", "https://example.com", "-login", "gopher")
	laptop.mustRun("add", "text", "-name", "note", "-text", "some text")
	laptop.mustRun("add", "binary", "-name", "key", "-file", file)
	laptop.mustAnswer("4111 1111 1111 1111\n123\n", "add", "card", "-name", "card", "-holder", "GOPHER", "-expiry", "12/30")
	if output := laptop.mustRun("sync"); output != "Synchronized: 0 received, 4 sent\n" {
		t.Fatalf("sync = %q", output)
	}

	// The vault file must not contain the secrets in the clear
	stored, err := os.ReadFile(filepath.Join(laptop.cfg.DataDir, "vault.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, plain := range []string{"secret", "some text", "4111", "example.com", "master password"} {
		if bytes.Contains(stored, []byte(plain)) {
			t.Fatalf("vault file contains %q", plain)
		}
	}

	phone.cfg.Password = "wrong password"
	if _, err = phone.run("login", "-l", "gopher"); err == nil {
		t.Fatal("login with a wrong master password error = nil")
	}
	phone.cfg.Password = "master password"
	phone.mustRun("login", "-l", "gopher")
	if output := phone.mustRun("sync"); output != "Synchronized: 4 received, 0 sent\n" {
		t.Fatalf("sync = %q", output)
	}
	if output := phone.mustRun("get", "site"); !strings.Contains(output, "Password: secret") || !strings.Contains(output, "Metadata: https://example.com") {
		t.Fatalf("get site = %q", output)
	}
	if output := phone.mustRun("get", "card"); !strings.Contains(output, "Number: 4111111111111111") {
		t.Fatalf("get card = %q", output)
	}
	saved := filepath.Join(t.TempDir(), "saved.bin")
	phone.mustRun("get", "key", "-o", saved)
	if content, err := os.ReadFile(saved); err != nil || !bytes.Equal(content, []byte{0, 1, 2, 255}) {
		t.Fatalf("saved binary = %v, %v", content, err)
	}

	phone.mustRun("edit", "note", "-text", "from phone")
	phone.mustRun("delete", "key")
	phone.mustRun("sync")
	laptop.mustAnswer("changed\n", "edit", "site", "-password")
	laptop.mustRun("sync")
	list := laptop.mustRun("list")
	if strings.Contains(list, "key") || !strings.Contains(list, "note") {
		t.Fatalf("list = %q", list)
	}
	if output := laptop.mustRun("get", "note"); !strings.Contains(output, "Text: from phone") {
		t.Fatalf("get note = %q", output)
	}

	// Both devices change the same secret, the later synchronization keeps both versions
	laptop.mustRun("edit", "note", "-text", "from laptop")
	phone.mustRun("edit", "note", "-text", "from phone again")
	laptop.mustRun("sync")
	if output := phone.mustRun("sync"); !strings.Contains(output, "Conflicts: 1") {
		t.Fatalf("sync = %q", output)
	}
	if output := phone.mustRun("get", "note"); !strings.Contains(output, "Text: from laptop") {
		t.Fatalf("get note = %q", output)
	}
	if output := phone.mustRun("get", "note (conflict)"); !strings.Contains(output, "Text: from phone again") {
		t.Fatalf("get conflict = %q", output)
	}

	phone.cfg.Password = "wrong password"
	if _, err = phone.run("list"); err == nil {
		t.Fatal("list with a wrong master password error = nil")
	}
	phone.cfg.Password = "master password"
	phone.mustRun("logout")
	if _, err = os.Stat(filepath.Join(phone.cfg.DataDir, "vault.json")); !os.IsNotExist(err) {
		t.Fatalf("vault file after logout: %v", err)
	}
}
