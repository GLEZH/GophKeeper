package grpcapi

import (
	"context"

	pb "github.com/GLEZH/GophKeeper/api"
	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// SaveRecord creates a record or replaces its payload when the version matches
func (s *Server) SaveRecord(ctx context.Context, request *pb.SaveRecordRequest) (*pb.RecordInfo, error) {
	userID, ok := userIDFromContext(ctx)
	if !ok {
		return nil, s.statusError(user.ErrUnauthenticated)
	}
	saved, err := s.records.Save(ctx, userID, request.GetId(), request.GetPayload(), request.GetVersion())
	if err != nil {
		return nil, s.statusError(err)
	}
	return recordInfo(saved), nil
}

// DeleteRecord marks a record as deleted when the version matches
func (s *Server) DeleteRecord(ctx context.Context, request *pb.DeleteRecordRequest) (*pb.RecordInfo, error) {
	userID, ok := userIDFromContext(ctx)
	if !ok {
		return nil, s.statusError(user.ErrUnauthenticated)
	}
	deleted, err := s.records.Delete(ctx, userID, request.GetId(), request.GetVersion())
	if err != nil {
		return nil, s.statusError(err)
	}
	return recordInfo(deleted), nil
}

// GetRecord returns one record with its payload
func (s *Server) GetRecord(ctx context.Context, request *pb.GetRecordRequest) (*pb.Record, error) {
	userID, ok := userIDFromContext(ctx)
	if !ok {
		return nil, s.statusError(user.ErrUnauthenticated)
	}
	found, err := s.records.Get(ctx, userID, request.GetId())
	if err != nil {
		return nil, s.statusError(err)
	}
	return pb.Record_builder{Info: recordInfo(found), Payload: found.Payload}.Build(), nil
}

// ListChanges returns the records changed after the given revision
func (s *Server) ListChanges(ctx context.Context, request *pb.ListChangesRequest) (*pb.ListChangesResponse, error) {
	userID, ok := userIDFromContext(ctx)
	if !ok {
		return nil, s.statusError(user.ErrUnauthenticated)
	}
	changes, revision, err := s.records.Changes(ctx, userID, request.GetSince())
	if err != nil {
		return nil, s.statusError(err)
	}
	items := make([]*pb.RecordInfo, 0, len(changes))
	for _, change := range changes {
		items = append(items, recordInfo(change))
	}
	return pb.ListChangesResponse_builder{Records: items, Revision: revision}.Build(), nil
}

func recordInfo(item record.Record) *pb.RecordInfo {
	return pb.RecordInfo_builder{
		Id:        item.ID.String(),
		Version:   item.Version,
		Revision:  item.Revision,
		Deleted:   item.Deleted,
		UpdatedAt: timestamppb.New(item.UpdatedAt),
	}.Build()
}
