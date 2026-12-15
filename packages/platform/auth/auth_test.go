package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v4"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const testSecret = "platform-test-secret-that-is-long-enough"

func newTestValidator(t *testing.T) *Validator {
	t.Helper()
	validator, err := NewValidator(testSecret)
	if err != nil {
		t.Fatalf("NewValidator: %v", err)
	}
	return validator
}

func TestNewValidatorRejectsEmptySecret(t *testing.T) {
	if _, err := NewValidator(""); err == nil {
		t.Fatal("empty secret was accepted")
	}
}

func TestGenerateParseRoundTrip(t *testing.T) {
	validator := newTestValidator(t)
	token, err := validator.Generate("user-1", []string{"driver", "user"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	claims, err := validator.Parse(token)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if claims.UserID != "user-1" || len(claims.Roles) != 2 || claims.Roles[0] != "driver" {
		t.Fatalf("claims = %+v", claims)
	}
}

func TestParseRejectsUntrustedTokens(t *testing.T) {
	validator := newTestValidator(t)

	other, err := NewValidator("a-completely-different-secret")
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := other.Generate("user-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Parse(foreign); err == nil {
		t.Fatal("token signed with another secret was accepted")
	}

	unsigned, err := jwt.NewWithClaims(jwt.SigningMethodNone, &Claims{UserID: "user-1"}).
		SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Parse(unsigned); err == nil {
		t.Fatal("alg=none token was accepted")
	}

	noSubject, err := jwt.NewWithClaims(jwt.SigningMethodHS256, &Claims{}).SignedString([]byte(testSecret))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Parse(noSubject); err == nil {
		t.Fatal("token without a user id was accepted")
	}
}

func TestGinMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	validator := newTestValidator(t)
	token, err := validator.Generate("user-7", []string{"driver"})
	if err != nil {
		t.Fatal(err)
	}

	newRouter := func(config ...GinConfig) *gin.Engine {
		router := gin.New()
		router.GET("/secured", validator.GinMiddleware(config...), func(c *gin.Context) {
			c.String(http.StatusOK, c.GetString(GinContextUserID))
		})
		return router
	}
	request := func(router *gin.Engine, target, header string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		return recorder
	}

	if got := request(newRouter(), "/secured", "Bearer "+token); got.Code != http.StatusOK || got.Body.String() != "user-7" {
		t.Fatalf("valid token: status/body = %d/%q", got.Code, got.Body.String())
	}
	if got := request(newRouter(), "/secured", ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("missing token: status = %d, want 401", got.Code)
	}
	if got := request(newRouter(), "/secured?token="+token, ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("query token without AllowQuery: status = %d, want 401", got.Code)
	}
	if got := request(newRouter(GinConfig{AllowQuery: true}), "/secured?token="+token, ""); got.Code != http.StatusOK {
		t.Fatalf("query token with AllowQuery: status = %d, want 200", got.Code)
	}
}

func TestGinMiddlewareExposesSessionToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	validator := newTestValidator(t)
	token, err := validator.Generate("user-9", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.GET("/token", validator.GinMiddleware(), func(c *gin.Context) {
		c.String(http.StatusOK, SessionTokenFromContext(c.Request.Context()))
	})
	req := httptest.NewRequest(http.MethodGet, "/token", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK || recorder.Body.String() != token {
		t.Fatalf("status/body = %d/%q, want 200/%q", recorder.Code, recorder.Body.String(), token)
	}
}

func TestUnaryInterceptor(t *testing.T) {
	validator := newTestValidator(t)
	token, err := validator.Generate("driver-1", []string{"driver"})
	if err != nil {
		t.Fatal(err)
	}

	interceptor := validator.UnaryInterceptor("/svc.Public/Method")
	handler := func(ctx context.Context, _ interface{}) (interface{}, error) {
		userID, _ := UserIDFromContext(ctx)
		return userID + ":" + boolText(HasRole(ctx, "driver")) + ":" + SessionTokenFromContext(ctx), nil
	}
	secured := &grpc.UnaryServerInfo{FullMethod: "/svc.Secure/Method"}

	if _, err := interceptor(context.Background(), nil, secured, handler); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("missing token: code = %v, want Unauthenticated", status.Code(err))
	}

	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
	result, err := interceptor(ctx, nil, secured, handler)
	if err != nil {
		t.Fatalf("valid token: %v", err)
	}
	if result != "driver-1:true:"+token {
		t.Fatalf("result = %v", result)
	}

	public := &grpc.UnaryServerInfo{FullMethod: "/svc.Public/Method"}
	result, err = interceptor(context.Background(), nil, public, handler)
	if err != nil {
		t.Fatalf("public method: %v", err)
	}
	if result != ":false:" {
		t.Fatalf("public result = %v", result)
	}
}

func TestGinRequireRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	validator := newTestValidator(t)

	newRouter := func() *gin.Engine {
		router := gin.New()
		router.GET("/driver", validator.GinMiddleware(), GinRequireRole("driver"), func(c *gin.Context) {
			c.Status(http.StatusOK)
		})
		return router
	}

	driverToken, err := validator.Generate("driver-1", []string{"driver"})
	if err != nil {
		t.Fatal(err)
	}
	userToken, err := validator.Generate("user-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		token  string
		status int
	}{
		{"driver role", driverToken, http.StatusOK},
		{"wrong role", userToken, http.StatusForbidden},
		{"anonymous", "", http.StatusUnauthorized},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/driver", nil)
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		recorder := httptest.NewRecorder()
		newRouter().ServeHTTP(recorder, req)
		if recorder.Code != tc.status {
			t.Errorf("%s: status = %d, want %d", tc.name, recorder.Code, tc.status)
		}
	}
}

func boolText(value bool) string {
	if value {
		return "true"
	}
	return "false"
}
