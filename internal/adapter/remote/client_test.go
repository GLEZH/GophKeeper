package remote

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/GLEZH/GophKeeper/api"
	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
	"github.com/GLEZH/GophKeeper/internal/tlstest"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const testID = record.ID("3f2c1d0e-9a4b-4c6d-8e7f-0123456789ab")

var testTime = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

// fakeKeeper answers every call with the same record and remembers the requests
type fakeKeeper struct {
	pb.UnimplementedKeeperServiceServer
	err           error
	authorization []string
	login         string
	password      string
	id            string
	payload       []byte
	version       int64
}

func (f *fakeKeeper) info() *pb.RecordInfo {
	return pb.RecordInfo_builder{Id: testID.String(), Version: 2, Revision: 5, UpdatedAt: timestamppb.New(testTime)}.Build()
}

func (f *fakeKeeper) remember(ctx context.Context) {
	md, _ := metadata.FromIncomingContext(ctx)
	f.authorization = md.Get(metadataKey)
}

func (f *fakeKeeper) Register(_ context.Context, request *pb.RegisterRequest) (*pb.AuthResponse, error) {
	f.login, f.password = request.GetLogin(), request.GetPassword()
	return pb.AuthResponse_builder{Token: "registered"}.Build(), f.err
}

func (f *fakeKeeper) Login(_ context.Context, request *pb.LoginRequest) (*pb.AuthResponse, error) {
	f.login, f.password = request.GetLogin(), request.GetPassword()
	return pb.AuthResponse_builder{Token: "logged"}.Build(), f.err
}

func (f *fakeKeeper) SaveRecord(ctx context.Context, request *pb.SaveRecordRequest) (*pb.RecordInfo, error) {
	f.remember(ctx)
	f.id, f.payload, f.version = request.GetId(), request.GetPayload(), request.GetVersion()
	return f.info(), f.err
}

func (f *fakeKeeper) DeleteRecord(ctx context.Context, request *pb.DeleteRecordRequest) (*pb.RecordInfo, error) {
	f.remember(ctx)
	f.id, f.version = request.GetId(), request.GetVersion()
	info := f.info()
	info.SetDeleted(true)
	return info, f.err
}

func (f *fakeKeeper) GetRecord(ctx context.Context, request *pb.GetRecordRequest) (*pb.Record, error) {
	f.remember(ctx)
	f.id = request.GetId()
	return pb.Record_builder{Info: f.info(), Payload: []byte("payload")}.Build(), f.err
}

func (f *fakeKeeper) ListChanges(ctx context.Context, request *pb.ListChangesRequest) (*pb.ListChangesResponse, error) {
	f.remember(ctx)
	f.version = request.GetSince()
	return pb.ListChangesResponse_builder{Records: []*pb.RecordInfo{f.info()}, Revision: 9}.Build(), f.err
}

// startKeeper serves the fake over TLS and returns its address with the trusted certificate file
// rejected builds a status like the server does: with the reason in the details
func rejected(t *testing.T, code codes.Code, reason pb.ErrorReason, message string) error {
	t.Helper()
	answer, err := status.New(code, message).WithDetails(&errdetails.ErrorInfo{Reason: reason.String(), Domain: errorDomain})
	if err != nil {
		t.Fatal(err)
	}
	return answer.Err()
}

func startKeeper(t *testing.T, keeper *fakeKeeper) (string, string) {
	t.Helper()
	certFile, keyFile := tlstest.Files(t)
	certificate, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	transport := credentials.NewTLS(&tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12})
	server := grpc.NewServer(grpc.Creds(transport))
	pb.RegisterKeeperServiceServer(server, keeper)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	return listener.Addr().String(), certFile
}

func newTestClient(t *testing.T, keeper *fakeKeeper) *Client {
	t.Helper()
	client := NewClient(startKeeper(t, keeper))
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestClientAuth(t *testing.T) {
	keeper := &fakeKeeper{}
	client := newTestClient(t, keeper)
	ctx := t.Context()

	token, err := client.Register(ctx, "gopher", "auth-key")
	if err != nil || token != "registered" || keeper.login != "gopher" || keeper.password != "auth-key" {
		t.Fatalf("Register() = %q, %v, request %q %q", token, err, keeper.login, keeper.password)
	}
	token, err = client.Login(ctx, "gopher", "auth-key")
	if err != nil || token != "logged" {
		t.Fatalf("Login() = %q, %v", token, err)
	}

	keeper.err = status.Error(codes.AlreadyExists, "login already taken")
	if _, err = client.Register(ctx, "gopher", "auth-key"); !errors.Is(err, user.ErrLoginTaken) {
		t.Fatalf("Register() error = %v", err)
	}
	keeper.err = status.Error(codes.Unauthenticated, "invalid credentials")
	if _, err = client.Login(ctx, "gopher", "wrong"); !errors.Is(err, user.ErrInvalidCredentials) {
		t.Fatalf("Login() error = %v", err)
	}
	keeper.err = rejected(t, codes.InvalidArgument, pb.ErrorReason_ERROR_REASON_INVALID_INPUT, "login is too long")
	if _, err = client.Login(ctx, "", ""); !errors.Is(err, user.ErrInvalidInput) {
		t.Fatalf("Login() error = %v", err)
	}
	// The reason wins over the code that the method would expect
	keeper.err = rejected(t, codes.Unauthenticated, pb.ErrorReason_ERROR_REASON_INVALID_CREDENTIALS, "wrong password")
	if _, err = client.Register(ctx, "gopher", "auth-key"); !errors.Is(err, user.ErrInvalidCredentials) {
		t.Fatalf("Register() error = %v", err)
	}
}

func TestEveryReasonIsKnown(t *testing.T) {
	for value, name := range pb.ErrorReason_name {
		if value == int32(pb.ErrorReason_ERROR_REASON_UNSPECIFIED) {
			continue
		}
		if _, ok := reasons[name]; !ok {
			t.Errorf("reason %s has no domain error", name)
		}
	}
}

func TestDomainErrorKeepsStatus(t *testing.T) {
	original := rejected(t, codes.InvalidArgument, pb.ErrorReason_ERROR_REASON_INVALID_RECORD_ID, "id must be a UUID")
	err := domainError(original, user.ErrUnauthenticated)
	if !errors.Is(err, record.ErrInvalidID) || err.Error() != record.ErrInvalidID.Error() {
		t.Fatalf("domainError() = %v", err)
	}
	if !errors.Is(err, original) || status.Code(err) != codes.InvalidArgument {
		t.Fatalf("domainError() lost the original status: %v", err)
	}

	// Without a reason only the code counts, a matching message is not enough
	err = domainError(status.Error(codes.InvalidArgument, record.ErrInvalidID.Error()), user.ErrUnauthenticated)
	if errors.Is(err, record.ErrInvalidID) {
		t.Fatalf("domainError() without a reason = %v", err)
	}
	other := status.New(codes.InvalidArgument, "bad")
	other, detailsErr := other.WithDetails(&errdetails.ErrorInfo{Reason: pb.ErrorReason_ERROR_REASON_INVALID_RECORD_ID.String(), Domain: "other"})
	if detailsErr != nil {
		t.Fatal(detailsErr)
	}
	if err = domainError(other.Err(), user.ErrUnauthenticated); errors.Is(err, record.ErrInvalidID) {
		t.Fatalf("domainError() with a foreign domain = %v", err)
	}
	if status.Code(domainError(status.Error(codes.Unavailable, "down"), user.ErrUnauthenticated)) != codes.Unavailable {
		t.Fatal("status is lost for an unavailable server")
	}
}

func TestClientRecords(t *testing.T) {
	keeper := &fakeKeeper{}
	client := newTestClient(t, keeper)
	ctx := t.Context()

	saved, err := client.SaveRecord(ctx, "token", testID, []byte("data"), 1)
	if err != nil || saved.ID != testID || saved.Version != 2 || saved.Revision != 5 || !saved.UpdatedAt.Equal(testTime) {
		t.Fatalf("SaveRecord() = %+v, %v", saved, err)
	}
	if keeper.id != testID.String() || string(keeper.payload) != "data" || keeper.version != 1 {
		t.Fatalf("SaveRecord() request = %q %q %d", keeper.id, keeper.payload, keeper.version)
	}
	if len(keeper.authorization) != 1 || keeper.authorization[0] != "Bearer token" {
		t.Fatalf("authorization = %v", keeper.authorization)
	}

	deleted, err := client.DeleteRecord(ctx, "token", testID, 2)
	if err != nil || !deleted.Deleted || keeper.version != 2 {
		t.Fatalf("DeleteRecord() = %+v, %v", deleted, err)
	}
	found, err := client.GetRecord(ctx, "token", testID)
	if err != nil || string(found.Payload) != "payload" || found.ID != testID || found.Version != 2 {
		t.Fatalf("GetRecord() = %+v, %v", found, err)
	}
	changes, revision, err := client.ListChanges(ctx, "token", 3)
	if err != nil || len(changes) != 1 || changes[0].ID != testID || revision != 9 || keeper.version != 3 {
		t.Fatalf("ListChanges() = %+v, %d, %v", changes, revision, err)
	}
}

func TestClientRecordErrors(t *testing.T) {
	keeper := &fakeKeeper{}
	client := newTestClient(t, keeper)
	tests := []struct {
		name    string
		err     error
		wantErr error
	}{
		{name: "unauthenticated", err: status.Error(codes.Unauthenticated, "authentication required"), wantErr: user.ErrUnauthenticated},
		{name: "not found", err: status.Error(codes.NotFound, "record not found"), wantErr: record.ErrNotFound},
		{name: "conflict", err: status.Error(codes.Aborted, "record version conflict"), wantErr: record.ErrVersionConflict},
		{name: "invalid id", err: rejected(t, codes.InvalidArgument, pb.ErrorReason_ERROR_REASON_INVALID_RECORD_ID, "bad id"), wantErr: record.ErrInvalidID},
		{name: "large payload", err: rejected(t, codes.InvalidArgument, pb.ErrorReason_ERROR_REASON_PAYLOAD_TOO_LARGE, "too big"), wantErr: record.ErrPayloadTooLarge},
		{name: "conflict with reason", err: rejected(t, codes.Aborted, pb.ErrorReason_ERROR_REASON_VERSION_CONFLICT, "stale"), wantErr: record.ErrVersionConflict},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			keeper.err = test.err
			ctx := t.Context()
			calls := map[string]func() error{
				"SaveRecord":   func() error { _, err := client.SaveRecord(ctx, "token", testID, []byte("data"), 1); return err },
				"DeleteRecord": func() error { _, err := client.DeleteRecord(ctx, "token", testID, 1); return err },
				"GetRecord":    func() error { _, err := client.GetRecord(ctx, "token", testID); return err },
				"ListChanges":  func() error { _, _, err := client.ListChanges(ctx, "token", 0); return err },
			}
			for method, call := range calls {
				if err := call(); !errors.Is(err, test.wantErr) {
					t.Fatalf("%s error = %v, want %v", method, err, test.wantErr)
				}
			}
		})
	}
}

func TestDomainErrorMessages(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "unknown argument", err: status.Error(codes.InvalidArgument, "bad field"), want: "server rejected the request: bad field"},
		{name: "unavailable", err: status.Error(codes.Unavailable, "connection refused"), want: "server is unavailable: connection refused"},
		{name: "deadline", err: status.Error(codes.DeadlineExceeded, "context deadline exceeded"), want: "server did not answer in time: context deadline exceeded"},
		{name: "internal", err: status.Error(codes.Internal, "internal server error"), want: "server error: internal server error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := domainError(test.err, user.ErrUnauthenticated).Error(); got != test.want {
				t.Fatalf("domainError() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestClientUnavailableServer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err = listener.Close(); err != nil {
		t.Fatal(err)
	}
	client := NewClient(address, "")
	t.Cleanup(func() { _ = client.Close() })
	if _, err = client.Login(t.Context(), "gopher", "auth-key"); err == nil || !strings.HasPrefix(err.Error(), "server is unavailable") {
		t.Fatalf("Login() error = %v", err)
	}
}

func TestClientTLS(t *testing.T) {
	address, certFile := startKeeper(t, &fakeKeeper{})

	trusted := NewClient(address, certFile)
	t.Cleanup(func() { _ = trusted.Close() })
	token, err := trusted.Login(t.Context(), "gopher", "auth-key")
	if err != nil || token != "logged" {
		t.Fatalf("Login() over TLS = %q, %v", token, err)
	}

	untrusted := NewClient(address, "")
	t.Cleanup(func() { _ = untrusted.Close() })
	if _, err = untrusted.Login(t.Context(), "gopher", "auth-key"); err == nil {
		t.Fatal("Login() with an unknown certificate error = nil")
	}
}

func TestClientConnectErrors(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.pem")
	if err := os.WriteFile(empty, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, caFile := range []string{filepath.Join(dir, "missing.pem"), empty} {
		client := NewClient("127.0.0.1:1", caFile)
		ctx := t.Context()
		calls := []func() error{
			func() error { _, err := client.Register(ctx, "gopher", "auth-key"); return err },
			func() error { _, err := client.Login(ctx, "gopher", "auth-key"); return err },
			func() error { _, err := client.SaveRecord(ctx, "token", testID, []byte("data"), 0); return err },
			func() error { _, err := client.DeleteRecord(ctx, "token", testID, 1); return err },
			func() error { _, err := client.GetRecord(ctx, "token", testID); return err },
			func() error { _, _, err := client.ListChanges(ctx, "token", 0); return err },
		}
		for _, call := range calls {
			if err := call(); err == nil {
				t.Fatalf("call with CA file %s error = nil", caFile)
			}
		}
		if err := client.Close(); err != nil {
			t.Fatalf("Close() of an unused client error = %v", err)
		}
	}
}

func TestClientClose(t *testing.T) {
	keeper := &fakeKeeper{}
	client := newTestClient(t, keeper)
	if _, err := client.Login(t.Context(), "gopher", "auth-key"); err != nil {
		t.Fatal(err)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("repeated Close() error = %v", err)
	}
	if _, err := client.Login(t.Context(), "gopher", "auth-key"); err != nil {
		t.Fatalf("Login() after Close() error = %v", err)
	}
}
