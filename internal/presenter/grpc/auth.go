package grpcapi

import (
	"context"
	"strings"

	pb "github.com/GLEZH/GophKeeper/api"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
	usecaseauth "github.com/GLEZH/GophKeeper/internal/usecase/auth"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// MetadataKey is the gRPC metadata key that carries the access token as "Bearer <token>"
const MetadataKey = "authorization"

// publicMethods lists the methods that are called before a token exists
var publicMethods = map[string]bool{
	pb.KeeperService_Register_FullMethodName: true,
	pb.KeeperService_Login_FullMethodName:    true,
}

// Register creates a user and returns an access token
func (s *Server) Register(ctx context.Context, request *pb.RegisterRequest) (*pb.AuthResponse, error) {
	token, err := s.auth.Register(ctx, usecaseauth.Credentials{Login: request.GetLogin(), Password: request.GetPassword()})
	if err != nil {
		return nil, s.statusError(err)
	}
	return pb.AuthResponse_builder{Token: token}.Build(), nil
}

// Login checks user credentials and returns an access token
func (s *Server) Login(ctx context.Context, request *pb.LoginRequest) (*pb.AuthResponse, error) {
	token, err := s.auth.Login(ctx, usecaseauth.Credentials{Login: request.GetLogin(), Password: request.GetPassword()})
	if err != nil {
		return nil, s.statusError(err)
	}
	return pb.AuthResponse_builder{Token: token}.Build(), nil
}

func (s *Server) authenticate(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	if publicMethods[info.FullMethod] {
		return handler(ctx, req)
	}
	token := tokenFromMetadata(ctx)
	if token == "" {
		return nil, status.Error(codes.Unauthenticated, user.ErrUnauthenticated.Error())
	}
	userID, err := s.tokens.Verify(token)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, user.ErrUnauthenticated.Error())
	}
	return handler(withUserID(ctx, userID), req)
}

func tokenFromMetadata(ctx context.Context) string {
	md, _ := metadata.FromIncomingContext(ctx)
	values := md.Get(MetadataKey)
	if len(values) != 1 {
		return ""
	}
	fields := strings.Fields(values[0])
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") {
		return ""
	}
	return fields[1]
}
