package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ehub/dispatch/db"

	"github.com/gin-gonic/gin"
)

type activeTaskStub struct{ userID string }

func (s *activeTaskStub) ActiveTasks(_ context.Context, userID string) ([]db.DriverTask, error) {
	s.userID = userID
	return []db.DriverTask{{ID: "delivery-1", ServiceType: "delivery", Status: "assigned"}}, nil
}

func TestDriverTaskFeedRequiresDriverSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reader := &activeTaskStub{}
	router := gin.New()
	router.GET("/tasks", RequireDriverSession(dispatchTestSecret), NewTasksHandler(reader).List)
	request := httptest.NewRequest(http.MethodGet, "/tasks", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "driver-1", []string{"driver"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || reader.userID != "driver-1" || !strings.Contains(response.Body.String(), "delivery-1") {
		t.Fatalf("status/user/body = %d/%q/%s", response.Code, reader.userID, response.Body.String())
	}
}
