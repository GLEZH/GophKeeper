package server

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/GLEZH/GophKeeper/api"
	"github.com/GLEZH/GophKeeper/internal/adapter/postgres"
	"github.com/GLEZH/GophKeeper/internal/config"
	"github.com/GLEZH/GophKeeper/internal/tlstest"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	testSchema = "gophkeeper_app_test"
	testSecret = "kq3V9xZp2LmR7tYw4NbC8dFh6JsG1aEu"
)

func TestNewValidation(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.pem")
	certFile, keyFile := tlstest.Files(t)
	tests := []struct {
		name string
		cfg  *config.Server
	}{
		{name: "nil config"},
		{name: "empty address", cfg: &config.Server{AuthSecret: testSecret, CertFile: certFile, KeyFile: keyFile}},
		{name: "empty secret", cfg: &config.Server{RunAddress: "127.0.0.1:0", CertFile: certFile, KeyFile: keyFile}},
		{name: "weak secret", cfg: &config.Server{RunAddress: "127.0.0.1:0", AuthSecret: "secret", CertFile: certFile, KeyFile: keyFile}},
		{name: "no TLS", cfg: &config.Server{RunAddress: "127.0.0.1:0", AuthSecret: testSecret}},
		{name: "certificate without key", cfg: &config.Server{RunAddress: "127.0.0.1:0", AuthSecret: testSecret, CertFile: certFile}},
		{name: "key without certificate", cfg: &config.Server{RunAddress: "127.0.0.1:0", AuthSecret: testSecret, KeyFile: keyFile}},
		{name: "missing certificate", cfg: &config.Server{RunAddress: "127.0.0.1:0", AuthSecret: testSecret, CertFile: missing, KeyFile: missing}},
		{name: "empty database URI", cfg: &config.Server{RunAddress: "127.0.0.1:0", AuthSecret: testSecret, CertFile: certFile, KeyFile: keyFile}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if server, err := New(t.Context(), test.cfg, zap.NewNop()); err == nil {
				server.Close()
				t.Fatal("New() error = nil")
			}
		})
	}
}

func TestAppServe(t *testing.T) {
	server := &App{grpc: grpc.NewServer(), log: zap.NewNop()}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- server.serve(ctx, listener) }()
	cancel()
	select {
	case err = <-done:
		if err != nil {
			t.Fatalf("serve() error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server shutdown timed out")
	}
	server.Close()
}

func TestAppRunListenError(t *testing.T) {
	server := &App{grpc: grpc.NewServer(), address: "invalid address", log: zap.NewNop()}
	if err := server.Run(t.Context()); err == nil {
		t.Fatal("Run() error = nil")
	}
}

func TestApp(t *testing.T) {
	uri := testDatabaseURI(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err = listener.Close(); err != nil {
		t.Fatal(err)
	}
	certFile, keyFile := tlstest.Files(t)
	server, err := New(t.Context(), &config.Server{RunAddress: address, DatabaseURI: uri, AuthSecret: testSecret, CertFile: certFile, KeyFile: keyFile}, nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(server.Close)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx) }()

	transport, err := credentials.NewClientTLSFromFile(certFile, "")
	if err != nil {
		t.Fatal(err)
	}
	connection, err := grpc.NewClient(address, grpc.WithTransportCredentials(transport))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	client := pb.NewKeeperServiceClient(connection)
	// The deadline only guards against a hang: every Register and Login runs bcrypt
	// with the default cost, which is slow under the race detector on CI runners
	callCtx, callCancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer callCancel()

	registered, err := client.Register(callCtx, pb.RegisterRequest_builder{Login: "gopher", Password: "auth-key"}.Build(), grpc.WaitForReady(true))
	if err != nil || registered.GetToken() == "" {
		t.Fatalf("Register() = %v, %v", registered, err)
	}
	if _, err = client.Register(callCtx, pb.RegisterRequest_builder{Login: "gopher", Password: "auth-key"}.Build()); status.Code(err) != codes.AlreadyExists {
		t.Fatalf("duplicate Register() code = %s", status.Code(err))
	}
	if _, err = client.Login(callCtx, pb.LoginRequest_builder{Login: "gopher", Password: "wrong"}.Build()); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("Login() with a wrong password code = %s", status.Code(err))
	}
	logged, err := client.Login(callCtx, pb.LoginRequest_builder{Login: "gopher", Password: "auth-key"}.Build())
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}

	id := "3f2c1d0e-9a4b-4c6d-8e7f-0123456789ab"
	if _, err = client.GetRecord(callCtx, pb.GetRecordRequest_builder{Id: id}.Build()); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("GetRecord() without a token code = %s", status.Code(err))
	}
	authCtx := metadata.AppendToOutgoingContext(callCtx, "authorization", "Bearer "+logged.GetToken())
	saved, err := client.SaveRecord(authCtx, pb.SaveRecordRequest_builder{Id: id, Payload: []byte("ciphertext")}.Build())
	if err != nil || saved.GetVersion() != 1 || saved.GetRevision() != 1 {
		t.Fatalf("SaveRecord() = %v, %v", saved, err)
	}
	if _, err = client.SaveRecord(authCtx, pb.SaveRecordRequest_builder{Id: id, Payload: []byte("stale"), Version: 7}.Build()); status.Code(err) != codes.Aborted {
		t.Fatalf("stale SaveRecord() code = %s", status.Code(err))
	}
	found, err := client.GetRecord(authCtx, pb.GetRecordRequest_builder{Id: id}.Build())
	if err != nil || string(found.GetPayload()) != "ciphertext" {
		t.Fatalf("GetRecord() = %v, %v", found, err)
	}
	changes, err := client.ListChanges(authCtx, &pb.ListChangesRequest{})
	if err != nil || len(changes.GetRecords()) != 1 || changes.GetRevision() != 1 {
		t.Fatalf("ListChanges() = %v, %v", changes, err)
	}
	deleted, err := client.DeleteRecord(authCtx, pb.DeleteRecordRequest_builder{Id: id, Version: 1}.Build())
	if err != nil || !deleted.GetDeleted() || deleted.GetVersion() != 2 {
		t.Fatalf("DeleteRecord() = %v, %v", deleted, err)
	}

	cancel()
	select {
	case err = <-done:
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server shutdown timed out")
	}
}

func testDatabaseURI(t *testing.T) string {
	t.Helper()
	uri := os.Getenv("TEST_DATABASE_URI")
	if uri == "" {
		t.Skip("TEST_DATABASE_URI is not set")
	}
	separator := "?"
	if strings.Contains(uri, "?") {
		separator = "&"
	}
	uri += separator + "search_path=" + testSchema
	database, err := postgres.NewDatabase(t.Context(), uri)
	if err != nil {
		t.Fatal(err)
	}
	// reset also runs in Cleanup, when t.Context is already cancelled
	reset := func() error {
		_, resetErr := database.Pool().Exec(context.Background(), `DROP SCHEMA IF EXISTS `+testSchema+` CASCADE; CREATE SCHEMA `+testSchema)
		return resetErr
	}
	if err = reset(); err != nil {
		database.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = reset()
		database.Close()
	})
	return uri
}
