package grpcserver

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"ehub/identity/services"
	"ehub/platform/auth"
	identitypb "ehub/proto/identity"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	identitypb.UnimplementedIdentityServiceServer
	svc *services.Service
}

func New(svc *services.Service) *Server {
	return &Server{svc: svc}
}

func (s *Server) UploadEvidence(ctx context.Context, req *identitypb.UploadEvidenceRequest) (*identitypb.UploadEvidenceResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	evidence, err := s.svc.UploadEvidence(ctx, userID, req.GetKind(), req.GetContentType(), req.GetContent())
	if err != nil {
		return nil, mapError(err)
	}
	return &identitypb.UploadEvidenceResponse{
		EvidenceId: evidence.ID,
		Kind:       evidence.Kind,
		ByteSize:   evidence.ByteSize,
		Sha256:     evidence.SHA256,
	}, nil
}

func (s *Server) SubmitVerification(ctx context.Context, req *identitypb.SubmitVerificationRequest) (*identitypb.SubmitVerificationResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	verification, err := s.svc.SubmitVerification(ctx, userID, services.SubmitInput{
		DocumentType:     req.GetDocumentType(),
		FrontEvidenceID:  req.GetFrontEvidenceId(),
		BackEvidenceID:   req.GetBackEvidenceId(),
		SelfieEvidenceID: req.GetSelfieEvidenceId(),
		ConsentVersion:   req.GetConsentVersion(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &identitypb.SubmitVerificationResponse{Verification: toProto(verification)}, nil
}

func (s *Server) GetMyVerification(ctx context.Context, _ *identitypb.GetMyVerificationRequest) (*identitypb.GetMyVerificationResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	verification, err := s.svc.GetMyVerification(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return &identitypb.GetMyVerificationResponse{}, nil
	}
	if err != nil {
		return nil, mapError(err)
	}
	return &identitypb.GetMyVerificationResponse{Verification: toProto(verification)}, nil
}

func (s *Server) CancelMyVerification(ctx context.Context, _ *identitypb.CancelMyVerificationRequest) (*identitypb.CancelMyVerificationResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	verification, err := s.svc.CancelMyVerification(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	return &identitypb.CancelMyVerificationResponse{Verification: toProto(verification)}, nil
}

func (s *Server) DeleteMyIdentity(ctx context.Context, _ *identitypb.DeleteMyIdentityRequest) (*identitypb.DeleteMyIdentityResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.svc.DeleteMyIdentity(ctx, userID); err != nil {
		return nil, mapError(err)
	}
	return &identitypb.DeleteMyIdentityResponse{Deleted: true}, nil
}

func (s *Server) CheckLiquorEligibility(ctx context.Context, _ *identitypb.CheckLiquorEligibilityRequest) (*identitypb.CheckLiquorEligibilityResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	eligibility, err := s.svc.CheckEligibility(ctx, userID)
	if err != nil {
		return nil, mapError(err)
	}
	return &identitypb.CheckLiquorEligibilityResponse{
		Eligible:         eligibility.Eligible,
		Status:           eligibility.Status,
		Reason:           eligibility.Reason,
		VerificationId:   eligibility.VerificationID,
		VerifiedFullName: eligibility.VerifiedFullName,
		VerifiedAt:       services.TimeString(eligibility.VerifiedAt),
		ExpiresAt:        services.TimeString(eligibility.ExpiresAt),
	}, nil
}

func (s *Server) ListVerificationQueue(ctx context.Context, req *identitypb.ListVerificationQueueRequest) (*identitypb.ListVerificationQueueResponse, error) {
	if !isAdmin(ctx) {
		return nil, status.Error(codes.PermissionDenied, "admin role required")
	}
	verifications, err := s.svc.ListQueue(ctx, req.GetStatus(), int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*identitypb.Verification, 0, len(verifications))
	for _, verification := range verifications {
		out = append(out, toProto(verification))
	}
	return &identitypb.ListVerificationQueueResponse{Verifications: out}, nil
}

func (s *Server) GetVerification(ctx context.Context, req *identitypb.GetVerificationRequest) (*identitypb.GetVerificationResponse, error) {
	if !isAdmin(ctx) {
		return nil, status.Error(codes.PermissionDenied, "admin role required")
	}
	detail, err := s.svc.GetDetail(ctx, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}
	evidence := make([]*identitypb.Evidence, 0, len(detail.Evidence))
	for _, item := range detail.Evidence {
		evidence = append(evidence, &identitypb.Evidence{
			Id:          item.ID,
			Kind:        item.Kind,
			ContentType: item.ContentType,
			ByteSize:    item.ByteSize,
			Sha256:      item.SHA256,
			UploadedAt:  services.TimeString(&item.CreatedAt),
		})
	}
	parts := strings.Fields(detail.Verification.AccountFullName)
	firstName, lastName := "", ""
	if len(parts) > 0 {
		firstName = parts[0]
		lastName = strings.Join(parts[1:], " ")
	}
	return &identitypb.GetVerificationResponse{Detail: &identitypb.VerificationDetail{
		Verification:     toProto(detail.Verification),
		AccountFullName:  detail.Verification.AccountFullName,
		AccountFirstName: firstName,
		AccountLastName:  lastName,
		Evidence:         evidence,
	}}, nil
}

func (s *Server) DownloadEvidence(ctx context.Context, req *identitypb.DownloadEvidenceRequest) (*identitypb.DownloadEvidenceResponse, error) {
	if !isAdmin(ctx) {
		return nil, status.Error(codes.PermissionDenied, "admin role required")
	}
	contentType, content, err := s.svc.ReadEvidence(ctx, req.GetVerificationId(), req.GetKind())
	if err != nil {
		return nil, mapError(err)
	}
	return &identitypb.DownloadEvidenceResponse{ContentType: contentType, Content: content}, nil
}

func (s *Server) ReviewVerification(ctx context.Context, req *identitypb.ReviewVerificationRequest) (*identitypb.ReviewVerificationResponse, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	if !isAdmin(ctx) {
		return nil, status.Error(codes.PermissionDenied, "admin role required")
	}
	verification, err := s.svc.Review(ctx, userID, req.GetId(), services.ReviewInput{
		Decision:        req.GetDecision(),
		FullName:        req.GetFullName(),
		DocumentNumber:  req.GetDocumentNumber(),
		DateOfBirth:     req.GetDateOfBirth(),
		IDExpiryDate:    req.GetIdExpiryDate(),
		RejectionReason: req.GetRejectionReason(),
		ReviewNote:      req.GetReviewNote(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &identitypb.ReviewVerificationResponse{Verification: toProto(verification)}, nil
}

func callerID(ctx context.Context) (string, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok || userID == "" {
		return "", status.Error(codes.Unauthenticated, "missing session token")
	}
	return userID, nil
}

func isAdmin(ctx context.Context) bool {
	return auth.HasRole(ctx, "admin") || auth.HasRole(ctx, "executive_admin")
}

func toProto(verification services.Verification) *identitypb.Verification {
	return &identitypb.Verification{
		Id:                   verification.ID,
		UserId:               verification.UserID,
		Status:               verification.Status,
		DocumentType:         verification.DocumentType,
		DocumentNumberMasked: verification.DocumentNumberMasked,
		VerifiedFullName:     verification.VerifiedFullName,
		DateOfBirth:          services.DateString(verification.DateOfBirth),
		IdExpiryDate:         services.DateString(verification.IDExpiryDate),
		Provider:             verification.Provider,
		NameMatch:            verification.NameMatch,
		RejectionReason:      verification.RejectionReason,
		SubmittedAt:          services.TimeString(&verification.ConsentAt),
		ReviewedAt:           services.TimeString(verification.ReviewedAt),
		VerifiedAt:           services.TimeString(verification.VerifiedAt),
		ExpiresAt:            services.TimeString(verification.ExpiresAt),
	}
}

func mapError(err error) error {
	switch {
	case errors.Is(err, services.ErrInvalidInput), errors.Is(err, services.ErrInvalidDecision):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, services.ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, services.ErrVerificationOpen):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, services.ErrNotEligible):
		return status.Error(codes.PermissionDenied, err.Error())
	case errors.Is(err, services.ErrProfileIncomplete),
		errors.Is(err, services.ErrEvidenceMissing),
		errors.Is(err, services.ErrEvidenceInvalid),
		errors.Is(err, services.ErrNameMismatch),
		errors.Is(err, services.ErrNotAdult),
		errors.Is(err, services.ErrIDExpired),
		errors.Is(err, services.ErrIDAlreadyUsed):
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		return status.Error(codes.Internal, "identity operation failed")
	}
}
