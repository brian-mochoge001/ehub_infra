package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ehub/platform/auth"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v4"
)

func TestRequireSessionUsesSignedUserID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const secret = "wallet-test-secret-that-is-long-enough"
	claims := auth.Claims{UserID: "user-123", RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))}}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.GET("/wallet", RequireSession(secret), func(c *gin.Context) { c.String(http.StatusOK, userID(c)) })
	request := httptest.NewRequest(http.MethodGet, "/wallet", nil)
	request.Header.Set("Authorization", "Bearer "+signed)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.String() != "user-123" {
		t.Fatalf("status/body = %d/%q", response.Code, response.Body.String())
	}
}

func TestRequireCallbackTokenRejectsMissingOrWrongToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/callback", RequireCallbackToken("01234567890123456789012345678901"), func(c *gin.Context) { c.Status(http.StatusOK) })
	for _, path := range []string{"/callback", "/callback?token=incorrect"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, nil))
		if response.Code != http.StatusUnauthorized {
			t.Errorf("%s status = %d, want 401", path, response.Code)
		}
	}
}
