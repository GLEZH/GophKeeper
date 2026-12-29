package grpcapi

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/GLEZH/GophKeeper/api"
	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
	usecaseauth "github.com/GLEZH/GophKeeper/internal/usecase/auth"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const testID = "3f2c1d0e-9a4b-4c6d-8e7f-0123456789ab"

type fakeAuth struct {
	credentials usecaseauth.Credentials
	err         error
}

func (f *fakeAuth) Register(_ context.Context, credentials usecaseauth.Credentials) (string, error) {
	f.credentials = credentials
	return "registered", f.err
}

func (f *fakeAuth) Login(_ context.Context, credentials usecaseauth.Credentials) (string, error) {
	f.credentials = credentials
	return "logged", f.err
}

type fakeRecords struct {
	result  record.Record
	items   []record.Record
	err     error
	panic   bool
	userID  user.ID
	id      string
	payload []byte
	version int64
}

func (f *fakeRecords) Save(_ context.Context, userID user.ID, id string, payload []byte, version int64) (record.Record, error) {
	f.userID, f.id, f.payload, f.version = userID, id, payload, version
	return f.result, f.err
}

func (f *fakeRecords) Delete(_ context.Context, userID user.ID, id string, version int64) (record.Record, error) {
	f.userID, f.id, f.version = userID, id, version
	return f.result, f.err
}

func (f *fakeRecords) Get(_ context.Context, userID user.ID, id string) (record.Record, error) {
	if f.panic {
		panic("test panic")
	}
	f.userID, f.id = userID, id
	return f.result, f.err
}

func (f *fakeRecords) Changes(_ context.Context, userID user.ID, since int64) ([]record.Record, int64, error) {
	f.userID, f.version = userID, since
	return f.items, 9, f.err
}

type fakeTokens struct{}

func (fakeTokens) Verify(value string) (user.ID, error) {
	if value != "ok" {
		return 0, errors.New("invalid token")
	}
	return 7, nil
}

type testServer struct {
	client  pb.KeeperServiceClient
	auth    *fakeAuth
	records *fakeRecords
	logs    *observer.ObservedLogs
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	auth, records := &fakeAuth{}, &fakeRecords{}
	core, logs := observer.New(zapcore.DebugLevel)
	server := NewServer(auth, records, fakeTokens{}, zap.New(core).Sugar())
	client := startServer(t, server.GRPC(), insecure.NewCredentials())
	return &testServer{client: client, auth: auth, records: records, logs: logs}
}

func startServer(t *testing.T, server *grpc.Server, transport credentials.TransportCredentials) pb.KeeperServiceClient {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	connection, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(transport))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	return pb.NewKeeperServiceClient(connection)
}

func authorized(t *testing.T) context.Context {
	return metadata.AppendToOutgoingContext(t.Context(), MetadataKey, "Bearer ok")
}

func TestAuthHandlers(t *testing.T) {
	server := newTestServer(t)
	tests := []struct {
		name      string
		login     bool
		err       error
		wantCode  codes.Code
		wantToken string
	}{
		{name: "register", wantToken: "registered"},
		{name: "register invalid", err: user.ErrInvalidInput, wantCode: codes.InvalidArgument},
		{name: "register conflict", err: user.ErrLoginTaken, wantCode: codes.AlreadyExists},
		{name: "register internal", err: errors.New("db"), wantCode: codes.Internal},
		{name: "login", login: true, wantToken: "logged"},
		{name: "login invalid input", login: true, err: user.ErrInvalidInput, wantCode: codes.InvalidArgument},
		{name: "login unauthorized", login: true, err: user.ErrInvalidCredentials, wantCode: codes.Unauthenticated},
		{name: "login internal", login: true, err: errors.New("db"), wantCode: codes.Internal},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server.auth.err = test.err
			var response *pb.AuthResponse
			var err error
			if test.login {
				response, err = server.client.Login(t.Context(), pb.LoginRequest_builder{Login: "user", Password: "pass"}.Build())
			} else {
				response, err = server.client.Register(t.Context(), pb.RegisterRequest_builder{Login: "user", Password: "pass"}.Build())
			}
			if status.Code(err) != test.wantCode {
				t.Fatalf("code = %s, want %s", status.Code(err), test.wantCode)
			}
			if response.GetToken() != test.wantToken {
				t.Fatalf("token = %q, want %q", response.GetToken(), test.wantToken)
			}
			if server.auth.credentials != (usecaseauth.Credentials{Login: "user", Password: "pass"}) {
				t.Fatalf("credentials = %+v", server.auth.credentials)
			}
		})
	}
}

func TestAuthenticate(t *testing.T) {
	server := newTestServer(t)
	tests := []struct {
		name     string
		values   []string
		wantCode codes.Code
	}{
		{name: "bearer", values: []string{"Bearer ok"}, wantCode: codes.OK},
		{name: "lower case scheme", values: []string{"bearer ok"}, wantCode: codes.OK},
		{name: "missing", wantCode: codes.Unauthenticated},
		{name: "no scheme", values: []string{"ok"}, wantCode: codes.Unauthenticated},
		{name: "another scheme", values: []string{"Basic ok"}, wantCode: codes.Unauthenticated},
		{name: "invalid token", values: []string{"Bearer invalid"}, wantCode: codes.Unauthenticated},
		{name: "two values", values: []string{"Bearer ok", "Bearer ok"}, wantCode: codes.Unauthenticated},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			for _, value := range test.values {
				ctx = metadata.AppendToOutgoingContext(ctx, MetadataKey, value)
			}
			server.records.userID = 0
			_, err := server.client.GetRecord(ctx, pb.GetRecordRequest_builder{Id: testID}.Build())
			if status.Code(err) != test.wantCode {
				t.Fatalf("code = %s, want %s", status.Code(err), test.wantCode)
			}
			if test.wantCode == codes.OK && server.records.userID != 7 {
				t.Fatalf("user id = %d, want 7", server.records.userID)
			}
			if test.wantCode != codes.OK && server.records.userID != 0 {
				t.Fatal("handler is called without authentication")
			}
		})
	}
}

func TestRecordHandlers(t *testing.T) {
	server := newTestServer(t)
	updatedAt := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	server.records.result = record.Record{ID: testID, Payload: []byte("payload"), Version: 2, Revision: 5, UpdatedAt: updatedAt}
	server.records.items = []record.Record{{ID: testID, Version: 2, Revision: 5}, {ID: "7b1e4c2a-5d3f-4a6b-9c8d-ba9876543210", Version: 3, Revision: 6, Deleted: true}}

	saved, err := server.client.SaveRecord(authorized(t), pb.SaveRecordRequest_builder{Id: testID, Payload: []byte("data"), Version: 1}.Build())
	if err != nil || saved.GetId() != testID || saved.GetVersion() != 2 || saved.GetRevision() != 5 || !saved.GetUpdatedAt().AsTime().Equal(updatedAt) {
		t.Fatalf("SaveRecord() = %v, %v", saved, err)
	}
	if server.records.userID != 7 || server.records.id != testID || string(server.records.payload) != "data" || server.records.version != 1 {
		t.Fatalf("Save() arguments = %+v", server.records)
	}

	deleted, err := server.client.DeleteRecord(authorized(t), pb.DeleteRecordRequest_builder{Id: testID, Version: 4}.Build())
	if err != nil || deleted.GetVersion() != 2 || server.records.version != 4 {
		t.Fatalf("DeleteRecord() = %v, %v", deleted, err)
	}

	found, err := server.client.GetRecord(authorized(t), pb.GetRecordRequest_builder{Id: testID}.Build())
	if err != nil || string(found.GetPayload()) != "payload" || found.GetInfo().GetVersion() != 2 {
		t.Fatalf("GetRecord() = %v, %v", found, err)
	}

	changes, err := server.client.ListChanges(authorized(t), pb.ListChangesRequest_builder{Since: 3}.Build())
	if err != nil || len(changes.GetRecords()) != 2 || changes.GetRevision() != 9 || !changes.GetRecords()[1].GetDeleted() || server.records.version != 3 {
		t.Fatalf("ListChanges() = %v, %v", changes, err)
	}
}

func TestRecordHandlerErrors(t *testing.T) {
	server := newTestServer(t)
	tests := []struct {
		name     string
		err      error
		wantCode codes.Code
	}{
		{name: "invalid id", err: record.ErrInvalidID, wantCode: codes.InvalidArgument},
		{name: "invalid version", err: record.ErrInvalidVersion, wantCode: codes.InvalidArgument},
		{name: "invalid revision", err: record.ErrInvalidRevision, wantCode: codes.InvalidArgument},
		{name: "empty payload", err: record.ErrEmptyPayload, wantCode: codes.InvalidArgument},
		{name: "large payload", err: record.ErrPayloadTooLarge, wantCode: codes.InvalidArgument},
		{name: "not found", err: record.ErrNotFound, wantCode: codes.NotFound},
		{name: "conflict", err: record.ErrVersionConflict, wantCode: codes.Aborted},
		{name: "unknown user", err: user.ErrNotFound, wantCode: codes.Unauthenticated},
		{name: "canceled", err: context.Canceled, wantCode: codes.Canceled},
		{name: "deadline", err: context.DeadlineExceeded, wantCode: codes.DeadlineExceeded},
		{name: "internal", err: errors.New("db"), wantCode: codes.Internal},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server.records.err = test.err
			calls := map[string]func() error{
				"SaveRecord": func() error {
					_, err := server.client.SaveRecord(authorized(t), pb.SaveRecordRequest_builder{Id: testID}.Build())
					return err
				},
				"DeleteRecord": func() error {
					_, err := server.client.DeleteRecord(authorized(t), pb.DeleteRecordRequest_builder{Id: testID}.Build())
					return err
				},
				"GetRecord": func() error {
					_, err := server.client.GetRecord(authorized(t), pb.GetRecordRequest_builder{Id: testID}.Build())
					return err
				},
				"ListChanges": func() error {
					_, err := server.client.ListChanges(authorized(t), &pb.ListChangesRequest{})
					return err
				},
			}
			for method, call := range calls {
				if err := call(); status.Code(err) != test.wantCode {
					t.Fatalf("%s code = %s, want %s", method, status.Code(err), test.wantCode)
				}
			}
		})
	}
}

func TestInternalErrorsAreHiddenAndLogged(t *testing.T) {
	server := newTestServer(t)
	server.records.err = errors.New("connection refused")
	_, err := server.client.GetRecord(authorized(t), pb.GetRecordRequest_builder{Id: testID}.Build())
	if status.Code(err) != codes.Internal || status.Convert(err).Message() != "internal server error" {
		t.Fatalf("GetRecord() error = %v", err)
	}
	failed := server.logs.FilterMessage("request failed").FilterField(zap.Any("error", server.records.err))
	if failed.Len() != 1 || server.logs.Len() != 1 || failed.All()[0].Level != zapcore.ErrorLevel {
		t.Fatalf("internal error must be logged once with its cause: %+v", server.logs.All())
	}
}

func TestRequestLogLevels(t *testing.T) {
	server := newTestServer(t)
	if _, err := server.client.GetRecord(authorized(t), pb.GetRecordRequest_builder{Id: testID}.Build()); err != nil {
		t.Fatal(err)
	}
	if _, err := server.client.GetRecord(t.Context(), pb.GetRecordRequest_builder{Id: testID}.Build()); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("GetRecord() without a token code = %s", status.Code(err))
	}
	server.records.err = record.ErrInvalidID
	if _, err := server.client.GetRecord(authorized(t), pb.GetRecordRequest_builder{Id: testID}.Build()); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("GetRecord() with an invalid id code = %s", status.Code(err))
	}
	entries := server.logs.All()
	want := []zapcore.Level{zapcore.InfoLevel, zapcore.DebugLevel, zapcore.DebugLevel}
	if len(entries) != len(want) {
		t.Fatalf("logs = %+v", entries)
	}
	for i, entry := range entries {
		if entry.Level != want[i] {
			t.Fatalf("entry %d level = %s, want %s: %+v", i, entry.Level, want[i], entry)
		}
	}
}

func TestUnknownErrorsAreLogged(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	server := NewServer(&fakeAuth{}, &fakeRecords{}, fakeTokens{}, zap.New(core).Sugar())
	handler := func(context.Context, any) (any, error) { return nil, errors.New("plain error") }
	_, err := server.logging(t.Context(), nil, &grpc.UnaryServerInfo{FullMethod: "/test"}, handler)
	if err == nil || logs.FilterMessage("request failed").Len() != 1 {
		t.Fatalf("logging() = %v, logs %+v", err, logs.All())
	}
}

func TestRecoverer(t *testing.T) {
	server := newTestServer(t)
	server.records.panic = true
	_, err := server.client.GetRecord(authorized(t), pb.GetRecordRequest_builder{Id: testID}.Build())
	if status.Code(err) != codes.Internal {
		t.Fatalf("code = %s, want %s", status.Code(err), codes.Internal)
	}
	failed := server.logs.FilterMessage("request failed").All()
	if len(failed) != 1 || server.logs.Len() != 1 {
		t.Fatalf("panic must be logged once: %+v", server.logs.All())
	}
	fields := failed[0].ContextMap()
	if stack, _ := fields["stack"].(string); stack == "" || !strings.Contains(fmt.Sprint(fields["error"]), "test panic") {
		t.Fatalf("panic entry = %+v", fields)
	}
	server.records.panic = false
	if _, err = server.client.GetRecord(authorized(t), pb.GetRecordRequest_builder{Id: testID}.Build()); err != nil {
		t.Fatalf("GetRecord() after panic error = %v", err)
	}
}

func TestHandlersWithoutUser(t *testing.T) {
	server := NewServer(&fakeAuth{}, &fakeRecords{}, fakeTokens{}, nil)
	ctx := t.Context()
	calls := []func() error{
		func() error { _, err := server.SaveRecord(ctx, &pb.SaveRecordRequest{}); return err },
		func() error { _, err := server.DeleteRecord(ctx, &pb.DeleteRecordRequest{}); return err },
		func() error { _, err := server.GetRecord(ctx, &pb.GetRecordRequest{}); return err },
		func() error { _, err := server.ListChanges(ctx, &pb.ListChangesRequest{}); return err },
	}
	for _, call := range calls {
		if err := call(); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("code = %s, want %s", status.Code(err), codes.Unauthenticated)
		}
	}
	if err := server.statusError(errors.New("db")); status.Code(err) != codes.Internal {
		t.Fatalf("statusError() without logger = %v", err)
	}
}

func TestTransportCredentials(t *testing.T) {
	certFile, keyFile := writeCertificate(t)
	transport, err := TransportCredentials(certFile, keyFile)
	if err != nil {
		t.Fatalf("TransportCredentials() error = %v", err)
	}
	server := NewServer(&fakeAuth{}, &fakeRecords{}, fakeTokens{}, nil)

	pemData, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pemData) {
		t.Fatal("certificate is not added to the pool")
	}
	client := startServer(t, server.GRPC(grpc.Creds(transport)), credentials.NewTLS(&tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}))
	response, err := client.Login(t.Context(), pb.LoginRequest_builder{Login: "user", Password: "pass"}.Build())
	if err != nil || response.GetToken() != "logged" {
		t.Fatalf("Login() over TLS = %v, %v", response, err)
	}

	if _, err = TransportCredentials(filepath.Join(t.TempDir(), "missing.pem"), keyFile); err == nil {
		t.Fatal("TransportCredentials() error = nil")
	}
}

func writeCertificate(t *testing.T) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "localhost"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certFile, keyFile := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err = os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile
}

func TestRejectionsCarryReasons(t *testing.T) {
	server := NewServer(&fakeAuth{}, &fakeRecords{}, fakeTokens{}, nil)
	for _, known := range rejections {
		err := server.statusError(fmt.Errorf("wrapped: %w", known.err))
		if status.Code(err) != known.code || reasonOf(t, err) != known.reason.String() {
			t.Fatalf("statusError(%v) = %v with reason %q", known.err, err, reasonOf(t, err))
		}
		if status.Convert(err).Message() != known.err.Error() {
			t.Fatalf("statusError(%v) message = %q", known.err, status.Convert(err).Message())
		}
	}
	if err := server.statusError(user.ErrNotFound); reasonOf(t, err) != pb.ErrorReason_ERROR_REASON_UNAUTHENTICATED.String() {
		t.Fatalf("statusError(user.ErrNotFound) = %v", err)
	}

	client := newTestServer(t).client
	_, err := client.GetRecord(t.Context(), pb.GetRecordRequest_builder{Id: testID}.Build())
	if reasonOf(t, err) != pb.ErrorReason_ERROR_REASON_UNAUTHENTICATED.String() {
		t.Fatalf("GetRecord() without a token = %v", err)
	}
}

func reasonOf(t *testing.T, err error) string {
	t.Helper()
	for _, detail := range status.Convert(err).Details() {
		if info, ok := detail.(*errdetails.ErrorInfo); ok && info.GetDomain() == ErrorDomain {
			return info.GetReason()
		}
	}
	return ""
}
