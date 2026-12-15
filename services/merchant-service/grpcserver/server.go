package grpcserver

import (
	"context"
	"errors"
	"time"

	"ehub/merchant/services"
	"ehub/platform/auth"
	merchantpb "ehub/proto/merchant"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	merchantpb.UnimplementedMerchantServiceServer
	service *services.MerchantService
}

func New(service *services.MerchantService) *Server {
	return &Server{service: service}
}

func caller(ctx context.Context) (string, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok || userID == "" {
		return "", status.Error(codes.Unauthenticated, "valid session required")
	}
	return userID, nil
}

func isAdmin(ctx context.Context) bool {
	return auth.HasRole(ctx, "admin") || auth.HasRole(ctx, "executive_admin")
}

func requireAdmin(ctx context.Context) error {
	if !isAdmin(ctx) {
		return status.Error(codes.PermissionDenied, "admin role required")
	}
	return nil
}

func mapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, services.ErrMerchantNotFound),
		errors.Is(err, services.ErrCapabilityNotFound),
		errors.Is(err, services.ErrDocumentNotFound),
		errors.Is(err, services.ErrStaffNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, services.ErrInvalidStatus),
		errors.Is(err, services.ErrInvalidDocument),
		errors.Is(err, services.ErrInvalidStaffUser),
		errors.Is(err, services.ErrInvalidStaffRole),
		errors.Is(err, services.ErrInvalidStaffStatus):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, services.ErrStaffAlreadyActive):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, services.ErrVerificationNotReady),
		errors.Is(err, services.ErrInvalidInvitation):
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		return status.Error(codes.Internal, err.Error())
	}
}

func (s *Server) RegisterMerchant(ctx context.Context, req *merchantpb.RegisterMerchantRequest) (*merchantpb.RegisterMerchantResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}

	m, err := s.service.RegisterMerchant(ctx, userID, req.Name, req.Description, req.LogoUrl, req.BannerUrl, req.PhoneNumber, req.Email, req.Address)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	return &merchantpb.RegisterMerchantResponse{
		Merchant: toProto(m),
	}, nil
}

func (s *Server) GetMerchant(ctx context.Context, req *merchantpb.GetMerchantRequest) (*merchantpb.GetMerchantResponse, error) {
	m, err := s.service.GetMerchantByID(ctx, req.MerchantId)
	if err != nil {
		return nil, mapError(err)
	}

	return &merchantpb.GetMerchantResponse{
		Merchant: toProto(m),
	}, nil
}

func (s *Server) GetManagedMerchant(ctx context.Context, req *merchantpb.GetManagedMerchantRequest) (*merchantpb.GetManagedMerchantResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	m, role, err := s.service.GetMerchantForMember(ctx, req.MerchantId, userID)
	if err != nil {
		return nil, mapError(err)
	}
	return &merchantpb.GetManagedMerchantResponse{
		Merchant:    toProto(m),
		AccessRole:  role,
		IsOwner:     role == "owner",
		Permissions: services.PermissionsForRole(role),
	}, nil
}

func (s *Server) ListMyMerchants(ctx context.Context, req *merchantpb.ListMyMerchantsRequest) (*merchantpb.ListMyMerchantsResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}

	merchants, err := s.service.GetMerchantsForUser(ctx, userID)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	var pbMerchants []*merchantpb.Merchant
	for _, m := range merchants {
		pbMerchants = append(pbMerchants, toProto(&m))
	}

	return &merchantpb.ListMyMerchantsResponse{
		Merchants: pbMerchants,
	}, nil
}

func (s *Server) EnrollCapability(ctx context.Context, req *merchantpb.EnrollCapabilityRequest) (*merchantpb.EnrollCapabilityResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.service.EnrollCapability(ctx, req.MerchantId, userID, req.ServiceType)
	if err != nil {
		return nil, mapError(err)
	}
	return &merchantpb.EnrollCapabilityResponse{Capability: toCapability(c)}, nil
}

func (s *Server) ListCapabilities(ctx context.Context, req *merchantpb.ListCapabilitiesRequest) (*merchantpb.ListCapabilitiesResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	caps, err := s.service.ListCapabilities(ctx, req.MerchantId, userID)
	if err != nil {
		return nil, mapError(err)
	}

	pbCaps := make([]*merchantpb.Capability, 0, len(caps))
	for i := range caps {
		pbCaps = append(pbCaps, toCapability(&caps[i]))
	}
	return &merchantpb.ListCapabilitiesResponse{Capabilities: pbCaps}, nil
}

func (s *Server) UpdateCapabilityStatus(ctx context.Context, req *merchantpb.UpdateCapabilityStatusRequest) (*merchantpb.UpdateCapabilityStatusResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	c, err := s.service.UpdateCapabilityStatus(ctx, req.MerchantId, req.ServiceType, req.Status, userID, req.Reason)
	if err != nil {
		return nil, mapError(err)
	}
	return &merchantpb.UpdateCapabilityStatusResponse{Capability: toCapability(c)}, nil
}

func (s *Server) UpdateStatus(ctx context.Context, req *merchantpb.UpdateStatusRequest) (*merchantpb.UpdateStatusResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	if err := s.service.UpdateStatus(ctx, req.MerchantId, userID, req.Status, req.Reason); err != nil {
		return nil, mapError(err)
	}
	return &merchantpb.UpdateStatusResponse{Success: true}, nil
}

func (s *Server) AddMerchantDocument(ctx context.Context, req *merchantpb.AddMerchantDocumentRequest) (*merchantpb.AddMerchantDocumentResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	document, err := s.service.AddDocument(ctx, req.MerchantId, userID, req.Type, req.Url)
	if err != nil {
		return nil, mapError(err)
	}
	return &merchantpb.AddMerchantDocumentResponse{Document: toDocument(document)}, nil
}

func (s *Server) ListMerchantDocuments(ctx context.Context, req *merchantpb.ListMerchantDocumentsRequest) (*merchantpb.ListMerchantDocumentsResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	var documents []services.Document
	if isAdmin(ctx) {
		documents, err = s.service.ListDocumentsForAdmin(ctx, req.MerchantId)
	} else {
		documents, err = s.service.ListDocumentsForOwner(ctx, req.MerchantId, userID)
	}
	if err != nil {
		return nil, mapError(err)
	}
	pbDocuments := make([]*merchantpb.Document, 0, len(documents))
	for i := range documents {
		pbDocuments = append(pbDocuments, toDocument(&documents[i]))
	}
	return &merchantpb.ListMerchantDocumentsResponse{Documents: pbDocuments}, nil
}

func (s *Server) SubmitVerification(ctx context.Context, req *merchantpb.SubmitVerificationRequest) (*merchantpb.SubmitVerificationResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	merchant, err := s.service.SubmitVerification(ctx, req.MerchantId, userID)
	if err != nil {
		return nil, mapError(err)
	}
	return &merchantpb.SubmitVerificationResponse{Merchant: toProto(merchant)}, nil
}

func (s *Server) ReviewMerchantDocument(ctx context.Context, req *merchantpb.ReviewMerchantDocumentRequest) (*merchantpb.ReviewMerchantDocumentResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	document, err := s.service.ReviewDocument(ctx, req.MerchantId, req.DocumentId, userID, req.Status, req.Notes)
	if err != nil {
		return nil, mapError(err)
	}
	return &merchantpb.ReviewMerchantDocumentResponse{Document: toDocument(document)}, nil
}

func (s *Server) ListVerificationQueue(ctx context.Context, req *merchantpb.ListVerificationQueueRequest) (*merchantpb.ListVerificationQueueResponse, error) {
	if _, err := caller(ctx); err != nil {
		return nil, err
	}
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	items, total, err := s.service.ListVerificationQueue(ctx, req.Status, req.Query, int(req.Limit), int(req.Offset))
	if err != nil {
		return nil, mapError(err)
	}
	pbItems := make([]*merchantpb.VerificationQueueItem, 0, len(items))
	for i := range items {
		pbItems = append(pbItems, toVerificationQueueItem(&items[i]))
	}
	return &merchantpb.ListVerificationQueueResponse{Items: pbItems, Total: int32(total)}, nil
}

func (s *Server) InviteMerchantStaff(ctx context.Context, req *merchantpb.InviteMerchantStaffRequest) (*merchantpb.InviteMerchantStaffResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	member, err := s.service.InviteStaff(ctx, req.MerchantId, userID, req.UserId, req.Role)
	if err != nil {
		return nil, mapError(err)
	}
	return &merchantpb.InviteMerchantStaffResponse{Staff: toStaff(member)}, nil
}

func (s *Server) ListMerchantStaff(ctx context.Context, req *merchantpb.ListMerchantStaffRequest) (*merchantpb.ListMerchantStaffResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	members, err := s.service.ListStaff(ctx, req.MerchantId, userID)
	if err != nil {
		return nil, mapError(err)
	}
	pbMembers := make([]*merchantpb.StaffMember, 0, len(members))
	for i := range members {
		pbMembers = append(pbMembers, toStaff(&members[i]))
	}
	return &merchantpb.ListMerchantStaffResponse{Staff: pbMembers}, nil
}

func (s *Server) UpdateMerchantStaff(ctx context.Context, req *merchantpb.UpdateMerchantStaffRequest) (*merchantpb.UpdateMerchantStaffResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	member, err := s.service.UpdateStaff(ctx, req.MerchantId, userID, req.StaffId, req.Role, req.Status)
	if err != nil {
		return nil, mapError(err)
	}
	return &merchantpb.UpdateMerchantStaffResponse{Staff: toStaff(member)}, nil
}

func (s *Server) AcceptMerchantStaffInvitation(ctx context.Context, req *merchantpb.AcceptMerchantStaffInvitationRequest) (*merchantpb.AcceptMerchantStaffInvitationResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	member, err := s.service.AcceptStaffInvitation(ctx, userID, req.Token)
	if err != nil {
		return nil, mapError(err)
	}
	return &merchantpb.AcceptMerchantStaffInvitationResponse{Staff: toStaff(member)}, nil
}

func (s *Server) CheckMerchantAccess(ctx context.Context, req *merchantpb.CheckMerchantAccessRequest) (*merchantpb.CheckMerchantAccessResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	access, err := s.service.CheckMerchantAccess(ctx, req.MerchantId, userID, req.Permission)
	if err != nil {
		return nil, mapError(err)
	}
	return &merchantpb.CheckMerchantAccessResponse{
		Allowed:     access.Allowed,
		Role:        access.Role,
		IsOwner:     access.IsOwner,
		Permissions: access.Permissions,
	}, nil
}

func (s *Server) GetVerificationReview(ctx context.Context, req *merchantpb.GetVerificationReviewRequest) (*merchantpb.GetVerificationReviewResponse, error) {
	if _, err := caller(ctx); err != nil {
		return nil, err
	}
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	review, err := s.service.GetVerificationReview(ctx, req.MerchantId)
	if err != nil {
		return nil, mapError(err)
	}
	pbDocuments := make([]*merchantpb.Document, 0, len(review.Documents))
	for i := range review.Documents {
		pbDocuments = append(pbDocuments, toDocument(&review.Documents[i]))
	}
	pbCapabilities := make([]*merchantpb.Capability, 0, len(review.Capabilities))
	for i := range review.Capabilities {
		pbCapabilities = append(pbCapabilities, toCapability(&review.Capabilities[i]))
	}
	pbLogs := make([]*merchantpb.VerificationLog, 0, len(review.Logs))
	for i := range review.Logs {
		pbLogs = append(pbLogs, toVerificationLog(&review.Logs[i]))
	}
	return &merchantpb.GetVerificationReviewResponse{
		Merchant:     toProto(review.Merchant),
		Documents:    pbDocuments,
		Capabilities: pbCapabilities,
		Logs:         pbLogs,
	}, nil
}

func toDocument(document *services.Document) *merchantpb.Document {
	reviewNotes := ""
	if document.ReviewNotes != nil {
		reviewNotes = *document.ReviewNotes
	}
	verifiedAt := ""
	if document.VerifiedAt != nil {
		verifiedAt = document.VerifiedAt.UTC().Format(time.RFC3339)
	}
	return &merchantpb.Document{
		Id:          document.ID,
		MerchantId:  document.MerchantID,
		Type:        document.Type,
		Url:         document.URL,
		Status:      document.Status,
		ReviewNotes: reviewNotes,
		ReviewedBy:  document.ReviewedBy,
		VerifiedAt:  verifiedAt,
		CreatedAt:   document.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:   document.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func toVerificationLog(entry *services.VerificationLog) *merchantpb.VerificationLog {
	return &merchantpb.VerificationLog{
		Id:         entry.ID,
		MerchantId: entry.MerchantID,
		ActorId:    entry.ActorID,
		OldStatus:  entry.OldStatus,
		NewStatus:  entry.NewStatus,
		Reason:     entry.Reason,
		CreatedAt:  entry.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func toVerificationQueueItem(item *services.VerificationQueueItem) *merchantpb.VerificationQueueItem {
	return &merchantpb.VerificationQueueItem{
		Merchant:              toProto(&item.Merchant),
		DocumentCount:         int32(item.DocumentCount),
		PendingDocumentCount:  int32(item.PendingDocumentCount),
		VerifiedDocumentCount: int32(item.VerifiedDocumentCount),
		RejectedDocumentCount: int32(item.RejectedDocumentCount),
		LastDocumentAt:        item.LastDocumentAt.UTC().Format(time.RFC3339),
	}
}

func toStaff(member *services.StaffMember) *merchantpb.StaffMember {
	acceptedAt := ""
	if member.AcceptedAt != nil {
		acceptedAt = member.AcceptedAt.UTC().Format(time.RFC3339)
	}
	return &merchantpb.StaffMember{
		Id:              member.ID,
		MerchantId:      member.MerchantID,
		UserId:          member.UserID,
		Role:            member.Role,
		Status:          member.Status,
		IsActive:        member.IsActive,
		InvitedBy:       member.InvitedBy,
		InvitationToken: member.InvitationToken,
		AcceptedAt:      acceptedAt,
		CreatedAt:       member.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:       member.UpdatedAt.UTC().Format(time.RFC3339),
		Permissions:     member.Permissions,
	}
}

func toCapability(c *services.Capability) *merchantpb.Capability {
	reviewedAt := ""
	if c.ReviewedAt != nil {
		reviewedAt = c.ReviewedAt.UTC().Format(time.RFC3339)
	}
	return &merchantpb.Capability{
		Id:          c.ID,
		MerchantId:  c.MerchantID,
		ServiceType: c.ServiceType,
		Status:      c.Status,
		ReviewedBy:  c.ReviewedBy,
		ReviewedAt:  reviewedAt,
		ReviewNote:  c.ReviewNote,
	}
}

func toProto(m *services.Merchant) *merchantpb.Merchant {
	return &merchantpb.Merchant{
		Id:                 m.ID,
		OwnerId:            m.OwnerID,
		Name:               m.Name,
		Description:        m.Description,
		LogoUrl:            m.LogoURL,
		BannerUrl:          m.BannerURL,
		PhoneNumber:        m.PhoneNumber,
		Email:              m.Email,
		Address:            m.Address,
		IsActive:           m.IsActive,
		VerificationStatus: m.VerificationStatus,
		Rating:             m.Rating,
		ReviewCount:        int32(m.ReviewCount),
		CreatedAt:          m.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:          m.UpdatedAt.UTC().Format(time.RFC3339),
	}
}
