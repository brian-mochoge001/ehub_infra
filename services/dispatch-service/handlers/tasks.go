package handlers

import (
	"context"
	"net/http"

	"ehub/dispatch/db"

	"github.com/gin-gonic/gin"
)

type ActiveTaskReader interface {
	ActiveTasks(context.Context, string) ([]db.DriverTask, error)
}

type TasksHandler struct{ reader ActiveTaskReader }

func NewTasksHandler(reader ActiveTaskReader) *TasksHandler { return &TasksHandler{reader: reader} }

func (h *TasksHandler) List(c *gin.Context) {
	userID, ok := c.Get("user_id")
	id, valid := userID.(string)
	if !ok || !valid || id == "" {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "valid driver session required"})
		return
	}
	tasks, err := h.reader.ActiveTasks(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not load active driver tasks"})
		return
	}
	c.JSON(http.StatusOK, tasks)
}
