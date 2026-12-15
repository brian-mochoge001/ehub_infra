package handlers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"ehub/auth/db"
	"ehub/auth/utils"

	firebase "firebase.google.com/go/v4/auth"
	"github.com/gin-gonic/gin"
)

// Sentinel errors returned by SyncUserCore so that every transport (HTTP, gRPC)
// can map failures to its own status/code without leaking implementation detail.
var (
	ErrInvalidFirebaseToken      = errors.New("invalid firebase token")
	ErrMissingEmail              = errors.New("email claim missing from firebase token")
	ErrInvalidProfileName        = errors.New("first name and last name must be 1-80 characters")
	ErrAccountDeleted            = errors.New("account has been deleted")
	ErrAccountBlacklisted        = errors.New("account is not active")
	ErrAccountDeleteConfirmation = errors.New("account deletion requires the DELETE confirmation")
)

type AuthHandler struct {
	Queries    *db.Queries
	DB         *sql.DB
	AuthClient *firebase.Client
}

func NewAuthHandler(queries *db.Queries, dbConn *sql.DB, authClient *firebase.Client) *AuthHandler {
	return &AuthHandler{
		Queries:    queries,
		DB:         dbConn,
		AuthClient: authClient,
	}
}

type SyncUserRequest struct {
	IDToken             string `json:"id_token" binding:"required"`
	Role                string `json:"role"`
	IncludeSessionToken bool   `json:"include_session_token"`
}

// SyncResult is the outcome of a successful SyncUserCore call.
type SyncResult struct {
	UserID string
	Email  string
	Roles  []string
	Token  string
}

// SyncUserCore verifies a Firebase ID token, upserts the user, applies an
// optional role and issues a session JWT. It is transport-agnostic so the HTTP
// and gRPC front-ends share exactly the same behaviour.
func (h *AuthHandler) SyncUserCore(ctx context.Context, idToken, role string) (*SyncResult, error) {
	if strings.TrimSpace(idToken) == "" {
		return nil, ErrInvalidFirebaseToken
	}

	fbToken, err := h.AuthClient.VerifyIDToken(ctx, idToken)
	if err != nil {
		return nil, ErrInvalidFirebaseToken
	}

	email, ok := fbToken.Claims["email"].(string)
	if !ok || email == "" {
		return nil, ErrMissingEmail
	}

	user, err := h.Queries.GetUserByEmail(ctx, email)
	if err != nil {
		if err != sql.ErrNoRows {
			return nil, err
		}

		// A deleted account keeps its primary key but has an anonymized email.
		// Look it up by the stable Firebase uid before creating a new row so a
		// deleted user cannot be resurrected and the insert does not collide.
		existing, lookupErr := h.Queries.GetUserByID(ctx, fbToken.UID)
		switch {
		case lookupErr == nil:
			user = existing
		case lookupErr != sql.ErrNoRows:
			return nil, lookupErr
		default:
			firstName, lastName := displayNameFromClaims(fbToken.Claims)
			user, err = h.Queries.CreateUser(ctx, db.CreateUserParams{
				ID:           fbToken.UID,
				Email:        email,
				PasswordHash: "firebase-managed",
				FirstName:    firstName,
				LastName:     lastName,
			})
			if err != nil {
				return nil, err
			}
		}
	}

	if IsAccountDeleted(user) {
		return nil, ErrAccountDeleted
	}
	if IsAccountBlacklisted(user) {
		return nil, ErrAccountBlacklisted
	}

	if role != "" {
		normalized := strings.ToLower(strings.TrimSpace(role))
		if IsSelfAssignableRole(normalized) {
			if err := h.Queries.AssignRoleToUser(ctx, db.AssignRoleToUserParams{
				UserID: user.ID,
				Role:   db.UserRoleType(normalized),
			}); err != nil {
				return nil, err
			}
		}
	}

	roles, err := h.fetchUserRoles(ctx, user.ID)
	if err != nil || len(roles) == 0 {
		roles = []string{"user"}
	}

	sessionToken, err := utils.GenerateJWT(user.ID, roles)
	if err != nil {
		return nil, err
	}

	return &SyncResult{UserID: user.ID, Email: user.Email, Roles: roles, Token: sessionToken}, nil
}

func (h *AuthHandler) SyncUser(c *gin.Context) {
	var req SyncUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}

	result, err := h.SyncUserCore(c.Request.Context(), req.IDToken, req.Role)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidFirebaseToken):
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid Firebase token"})
		case errors.Is(err, ErrMissingEmail):
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Email claim missing from Firebase token"})
		case errors.Is(err, ErrAccountDeleted):
			c.JSON(http.StatusForbidden, gin.H{"error": "Account has been deleted"})
		case errors.Is(err, ErrAccountBlacklisted):
			c.JSON(http.StatusForbidden, gin.H{"error": "Account is not active"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to sync user"})
		}
		return
	}

	c.SetCookie("session_token", result.Token, 3600*24*7, "/", "", true, true)

	response := gin.H{
		"user_id": result.UserID,
		"email":   result.Email,
		"roles":   result.Roles,
	}
	if req.IncludeSessionToken {
		response["session_token"] = result.Token
	}
	c.JSON(http.StatusOK, response)
}

func (h *AuthHandler) Logout(c *gin.Context) {
	c.SetCookie("session_token", "", -1, "/", "", true, true)
	c.JSON(http.StatusOK, gin.H{"message": "Logged out successfully"})
}

func (h *AuthHandler) fetchUserRoles(ctx context.Context, userID string) ([]string, error) {
	var rolesStr sql.NullString
	err := h.DB.QueryRowContext(ctx,
		"SELECT string_agg(role::text, ',') FROM user_roles WHERE user_id = $1",
		userID).Scan(&rolesStr)

	if err != nil || !rolesStr.Valid {
		return []string{"user"}, nil
	}

	roles := NormalizeRoles(strings.Split(rolesStr.String, ","))
	return roles, nil
}

// GetUserProfileCore returns the account name used by identity-service for
// national-ID matching. The caller must authorize the user id at the transport
// layer.
func (h *AuthHandler) GetUserProfileCore(ctx context.Context, userID string) (db.User, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return db.User{}, sql.ErrNoRows
	}
	return h.Queries.GetUserByID(ctx, userID)
}

// UpdateMyProfileCore lets a signed-in user correct their account name before
// identity verification. A missing last name is allowed; a placeholder first
// name is not.
func (h *AuthHandler) UpdateMyProfileCore(ctx context.Context, userID, firstName, lastName string) (db.User, error) {
	userID = strings.TrimSpace(userID)
	firstName = strings.TrimSpace(firstName)
	lastName = strings.TrimSpace(lastName)
	if userID == "" || firstName == "" || firstName == "User" ||
		utf8.RuneCountInString(firstName) > 80 || utf8.RuneCountInString(lastName) > 80 {
		return db.User{}, ErrInvalidProfileName
	}
	return h.Queries.UpdateUserName(ctx, userID, firstName, sql.NullString{String: lastName, Valid: lastName != ""})
}

// UserRolesCore returns the roles currently stored for a user. The transport
// layer uses it to keep token validation aligned with role changes and account
// deletion instead of trusting a stale JWT forever.
func (h *AuthHandler) UserRolesCore(ctx context.Context, userID string) ([]string, error) {
	return h.fetchUserRoles(ctx, strings.TrimSpace(userID))
}

// DeleteMyAccountCore anonymizes the caller's account, removes its roles and
// leaves the primary key in place so retained order/financial rows keep a valid
// foreign key. National-ID evidence is purged by the gateway through
// identity-service before this call; this method does not touch another schema.
func (h *AuthHandler) DeleteMyAccountCore(ctx context.Context, userID, confirmation string) error {
	userID = strings.TrimSpace(userID)
	if strings.TrimSpace(confirmation) != "DELETE" {
		return ErrAccountDeleteConfirmation
	}
	if userID == "" {
		return ErrAccountDeleted
	}

	user, err := h.Queries.GetUserByID(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAccountDeleted
	}
	if err != nil {
		return err
	}
	if IsAccountDeleted(user) {
		return ErrAccountDeleted
	}

	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	queries := h.Queries.WithTx(tx)
	if err := queries.AnonymizeUser(ctx, userID); err != nil {
		return err
	}
	if err := queries.DeleteUserRoles(ctx, userID); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteFirebaseUser removes the Firebase identity after the local account row
// has been anonymized. It is safe to retry: an already-missing Firebase user is
// treated as success.
func (h *AuthHandler) DeleteFirebaseUser(ctx context.Context, userID string) error {
	if h.AuthClient == nil {
		return nil
	}
	if err := h.AuthClient.DeleteUser(ctx, userID); err != nil && !firebase.IsUserNotFound(err) {
		return err
	}
	return nil
}

// IsAccountDeleted reports whether an account has already been anonymized by
// DeleteMyAccountCore. The status-note prefix is the marker used because it
// predates a dedicated deleted_at column.
func IsAccountDeleted(user db.User) bool {
	if !user.StatusNotes.Valid {
		return false
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(user.StatusNotes.String)), "account deleted at ")
}

// IsAccountBlacklisted reports whether the account is administratively banned.
// A deleted account is also marked blacklisted, so callers should check
// IsAccountDeleted first when they need the more specific reason.
func IsAccountBlacklisted(user db.User) bool {
	return user.IsBlacklisted.Valid && user.IsBlacklisted.Bool
}

// displayNameFromClaims derives an initial account name from the Firebase
// display-name claim. Users can correct it later through UpdateMyProfile.
func displayNameFromClaims(claims map[string]interface{}) (string, sql.NullString) {
	name, _ := claims["name"].(string)
	parts := strings.Fields(name)
	if len(parts) == 0 {
		return "User", sql.NullString{}
	}
	first := parts[0]
	last := strings.Join(parts[1:], " ")
	return first, sql.NullString{String: last, Valid: last != ""}
}
