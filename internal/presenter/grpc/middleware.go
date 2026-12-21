package grpcapi

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// internalMessage is the only text a client sees about a failure on the server
const internalMessage = "internal server error"

// internalError hides the cause of a server failure from the client and keeps it for the log
//
// The gRPC server takes the status from GRPCStatus, so the cause never leaves the process
type internalError struct {
	cause error
	stack string
}

func (e *internalError) Error() string {
	return e.cause.Error()
}

func (e *internalError) Unwrap() error {
	return e.cause
}

// GRPCStatus returns the status sent to the client
func (e *internalError) GRPCStatus() *status.Status {
	return status.New(codes.Internal, internalMessage)
}

// logging writes one entry per request
//
// Successful calls are logged at the info level and rejected ones at the debug
// level, because invalid input or a missing token is a regular answer. Server
// failures are logged at the error level together with their cause
func (s *Server) logging(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	started := time.Now()
	response, err := handler(ctx, req)
	if s.log == nil {
		return response, err
	}
	code := status.Code(err)
	fields := []any{"method", info.FullMethod, "code", code.String(), "duration", time.Since(started)}
	var internal *internalError
	switch {
	case errors.As(err, &internal):
		fields = append(fields, "error", internal.cause)
		if internal.stack != "" {
			fields = append(fields, "stack", internal.stack)
		}
		s.log.Errorw("request failed", fields...)
	case code == codes.OK:
		s.log.Infow("request", fields...)
	case code == codes.Unknown || code == codes.Internal || code == codes.DataLoss:
		s.log.Errorw("request failed", append(fields, "error", err)...)
	default:
		s.log.Debugw("request rejected", fields...)
	}
	return response, err
}

// recoverer turns a panic into an internal error that the logging interceptor writes with the stack
func (s *Server) recoverer(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (response any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			response, err = nil, &internalError{cause: fmt.Errorf("panic: %v", recovered), stack: string(debug.Stack())}
		}
	}()
	return handler(ctx, req)
}
