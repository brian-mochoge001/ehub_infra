// Package grpcserver exposes the auth-service over gRPC. It is a thin adapter
// over handlers.AuthHandler so HTTP and gRPC share one implementation.
package grpcserver

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"ehub/auth/db"
	"ehub/auth/handlers"
	"ehub/auth/utils"
	authpb "ehub/proto/auth"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type Server struct {
	authpb.UnimplementedAuthServiceServer
	handler *handlers.AuthHandler
}

func New(handler *handlers.AuthHandler) *Server {
	return &Server{handler: handler}
}

func (s *Server) SyncUser(ctx context.Context, req *authpb.SyncUserRequest) (*authpb.SyncUserResponse, error) {
	result, err := s.handler.SyncUserCore(ctx, req.GetIdToken(), req.GetRole())
	if err != nil {
		switch {
		case errors.Is(err, handlers.ErrInvalidFirebaseToken):
			return nil, status.Error(codes.Unauthenticated, "invalid Firebase token")
		case errors.Is(err, handlers.ErrMissingEmail):
			return nil, status.Error(codes.Unauthenticated, "email claim missing from Firebase token")
		case errors.Is(err, handlers.ErrAccountDeleted):
			return nil, status.Error(codes.PermissionDenied, "account has been deleted")
		case errors.Is(err, handlers.ErrAccountBlacklisted):
			return nil, status.Error(codes.PermissionDenied, "account is not active")
		default:
			return nil, status.Error(codes.Internal, "failed to sync user")
		}
	}

	resp := &authpb.SyncUserResponse{
		UserId: result.UserID,
		Email:  result.Email,
		Roles:  result.Roles,
	}
	if req.GetIncludeSessionToken() {
		resp.SessionToken = result.Token
	}
	return resp, nil
}

func (s *Server) ValidateToken(ctx context.Context, req *authpb.ValidateTokenRequest) (*authpb.ValidateTokenResponse, error) {
	claims, err := utils.ValidateJWT(req.GetToken())
	if err != nil || claims == nil || claims.UserID == "" {
		return &authpb.ValidateTokenResponse{Valid: false}, nil
	}

	// Stateless JWTs remain cryptographically valid until they expire, so the
	// account row is the authority for deletion/blacklisting and current roles.
	user, err := s.handler.GetUserProfileCore(ctx, claims.UserID)
	if err != nil {
		return &authpb.ValidateTokenResponse{Valid: false}, nil
	}
	if handlers.IsAccountDeleted(user) || handlers.IsAccountBlacklisted(user) {
		return &authpb.ValidateTokenResponse{Valid: false}, nil
	}
	roles, err := s.handler.UserRolesCore(ctx, claims.UserID)
	if err != nil {
		return &authpb.ValidateTokenResponse{Valid: false}, nil
	}
	return &authpb.ValidateTokenResponse{
		Valid:  true,
		UserId: claims.UserID,
		Roles:  roles,
	}, nil
}

func (s *Server) GetUserProfile(ctx context.Context, req *authpb.GetUserProfileRequest) (*authpb.GetUserProfileResponse, error) {
	callerID, err := sessionUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetUserId() != "" && req.GetUserId() != callerID {
		return nil, status.Error(codes.PermissionDenied, "can only read your own profile")
	}
	user, err := s.handler.GetUserProfileCore(ctx, callerID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "user not found")
	}
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to load profile")
	}
	return profileResponse(user), nil
}

func (s *Server) UpdateMyProfile(ctx context.Context, req *authpb.UpdateMyProfileRequest) (*authpb.UpdateMyProfileResponse, error) {
	callerID, err := sessionUserID(ctx)
	if err != nil {
		return nil, err
	}
	user, err := s.handler.UpdateMyProfileCore(ctx, callerID, req.GetFirstName(), req.GetLastName())
	if errors.Is(err, handlers.ErrInvalidProfileName) {
		return nil, status.Error(codes.InvalidArgument, "first name is required; names must be at most 80 characters")
	}
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to update profile")
	}
	return &authpb.UpdateMyProfileResponse{
		UserId:      user.ID,
		Email:       user.Email,
		FirstName:   user.FirstName,
		LastName:    user.LastName.String,
		DateOfBirth: dateString(user.DateOfBirth),
	}, nil
}

// DeleteMyAccount is the auth-service half of self-service deletion. The
// gateway purges identity evidence first, then calls this RPC to anonymize the
// account, remove its roles and delete the Firebase identity. The local row
// keeps its primary key so retained order/financial rows remain valid, while
// SyncUser refuses to recreate the deleted account.
func (s *Server) DeleteMyAccount(ctx context.Context, req *authpb.DeleteMyAccountRequest) (*authpb.DeleteMyAccountResponse, error) {
	callerID, err := sessionUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.handler.DeleteMyAccountCore(ctx, callerID, req.GetConfirmation()); err != nil {
		switch {
		case errors.Is(err, handlers.ErrAccountDeleteConfirmation):
			return nil, status.Error(codes.InvalidArgument, "type DELETE to confirm account deletion")
		case errors.Is(err, handlers.ErrAccountDeleted):
			// Idempotent retry: the local account is already anonymized, but the
			// Firebase identity may still need removing after an earlier failure.
		default:
			return nil, status.Error(codes.Internal, "failed to delete account")
		}
	}
	if err := s.handler.DeleteFirebaseUser(ctx, callerID); err != nil {
		return nil, status.Error(codes.Internal, "account data deleted but Firebase identity removal failed; retry")
	}
	return &authpb.DeleteMyAccountResponse{Deleted: true}, nil
}

func profileResponse(user db.User) *authpb.GetUserProfileResponse {
	return &authpb.GetUserProfileResponse{
		UserId:      user.ID,
		Email:       user.Email,
		FirstName:   user.FirstName,
		LastName:    user.LastName.String,
		DateOfBirth: dateString(user.DateOfBirth),
	}
}

func sessionUserID(ctx context.Context) (string, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "missing session token")
	}
	token := ""
	for _, key := range []string{"authorization", "session_token"} {
		for _, value := range md.Get(key) {
			value = strings.TrimSpace(value)
			if strings.HasPrefix(strings.ToLower(value), "bearer ") {
				value = strings.TrimSpace(value[7:])
			}
			if value != "" {
				token = value
				break
			}
		}
	}
	if token == "" {
		return "", status.Error(codes.Unauthenticated, "missing session token")
	}
	claims, err := utils.ValidateJWT(token)
	if err != nil || claims == nil || claims.UserID == "" {
		return "", status.Error(codes.Unauthenticated, "invalid session token")
	}
	return claims.UserID, nil
}

func dateString(value sql.NullTime) string {
	if !value.Valid {
		return ""
	}
	return value.Time.Format("2006-01-02")
}
