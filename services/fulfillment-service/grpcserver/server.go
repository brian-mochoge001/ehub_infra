// Package grpcserver exposes the fulfillment-service over gRPC. It delegates to
// the same db.Store and transition rules used by the HTTP handlers.
package grpcserver

import (
	"context"

	"ehub/fulfillment/db"
	"ehub/fulfillment/services"
	fulfillmentpb "ehub/proto/fulfillment"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	fulfillmentpb.UnimplementedFulfillmentServiceServer
	store *db.Store
}

func New(store *db.Store) *Server {
	return &Server{store: store}
}

func (s *Server) GetOrderStatus(ctx context.Context, req *fulfillmentpb.GetOrderStatusRequest) (*fulfillmentpb.GetOrderStatusResponse, error) {
	if req.GetOrderId() == "" {
		return nil, status.Error(codes.InvalidArgument, "order_id is required")
	}
	current, err := s.store.GetOrderStatus(ctx, req.GetOrderId())
	if err != nil {
		return nil, status.Error(codes.NotFound, "order not found")
	}
	return &fulfillmentpb.GetOrderStatusResponse{OrderId: req.GetOrderId(), Status: current}, nil
}

func (s *Server) AssignDriver(ctx context.Context, req *fulfillmentpb.AssignDriverRequest) (*fulfillmentpb.AssignDriverResponse, error) {
	if req.GetOrderId() == "" || req.GetDriverId() == "" {
		return nil, status.Error(codes.InvalidArgument, "order_id and driver_id are required")
	}
	if err := s.store.AssignDriver(ctx, req.GetOrderId(), req.GetDriverId()); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &fulfillmentpb.AssignDriverResponse{
		OrderId:  req.GetOrderId(),
		DriverId: req.GetDriverId(),
		Status:   "assigned",
	}, nil
}

func (s *Server) UpdateStatus(ctx context.Context, req *fulfillmentpb.UpdateStatusRequest) (*fulfillmentpb.UpdateStatusResponse, error) {
	if req.GetOrderId() == "" {
		return nil, status.Error(codes.InvalidArgument, "order_id is required")
	}
	current, err := s.store.GetOrderStatus(ctx, req.GetOrderId())
	if err != nil {
		return nil, status.Error(codes.NotFound, "order not found")
	}
	if req.GetFromStatus() != "" && services.NormalizeStatus(req.GetFromStatus()) != services.NormalizeStatus(current) {
		return nil, status.Error(codes.FailedPrecondition, "order is not in the expected status")
	}
	next := services.NormalizeStatus(req.GetToStatus())
	if !services.StatusTransitionAllowed(current, next) {
		return nil, status.Error(codes.InvalidArgument, "invalid status transition")
	}
	if err := s.store.UpdateOrderStatus(ctx, req.GetOrderId(), next); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &fulfillmentpb.UpdateStatusResponse{OrderId: req.GetOrderId(), Status: next}, nil
}
