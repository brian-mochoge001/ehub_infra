package handlers

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"ehub/clients"
	"ehub/platform/auth"
	"ehub/platform/realtime"
	dispatchpb "ehub/proto/dispatch"

	"github.com/gin-gonic/gin"
)

const streamHeartbeatInterval = 15 * time.Second

// StreamDriverEvents pushes ride and delivery offers to the authenticated
// driver. It is a server-sent event stream; the polled feeds remain available
// as the recovery path.
func (g *Gateway) StreamDriverEvents(c *gin.Context) {
	if g.realtime == nil {
		writeProblem(c, http.StatusServiceUnavailable, "realtime stream is unavailable")
		return
	}
	driverID := userID(c)
	events, stop, err := g.realtime.Subscribe(c.Request.Context(), realtime.DriverChannel(driverID))
	if err != nil {
		writeProblem(c, http.StatusServiceUnavailable, "realtime stream is unavailable")
		return
	}
	writeEventStream(c, events, stop)
}

// StreamTripLocations pushes the assigned driver's live position to a rider or
// driver who is party to the trip. GetTrip performs the authorization check;
// the gateway only subscribes to the location channel, never the driver's offer
// channel.
func (g *Gateway) StreamTripLocations(c *gin.Context) {
	if g.realtime == nil {
		writeProblem(c, http.StatusServiceUnavailable, "realtime stream is unavailable")
		return
	}
	tripID := c.Param("id")
	if tripID == "" {
		writeProblem(c, http.StatusBadRequest, "trip id is required")
		return
	}
	resp, err := g.clients.Dispatch.GetTrip(streamRequestContext(c), &dispatchpb.GetTripRequest{TripId: tripID})
	if err != nil {
		writeGRPCError(c, err)
		return
	}
	driverID := resp.GetTrip().GetDriverId()
	if driverID == "" {
		writeProblem(c, http.StatusConflict, "driver is not assigned yet")
		return
	}
	events, stop, err := g.realtime.Subscribe(c.Request.Context(), realtime.DriverLocationChannel(driverID))
	if err != nil {
		writeProblem(c, http.StatusServiceUnavailable, "realtime stream is unavailable")
		return
	}
	writeEventStream(c, events, stop)
}

// streamRequestContext forwards a query-parameter token to the gRPC call. The
// global session middleware deliberately does not read query tokens, so the
// stream route opts in explicitly (EventSource cannot set an Authorization
// header in a browser).
func streamRequestContext(c *gin.Context) context.Context {
	ctx := c.Request.Context()
	if auth.TokenFromGin(c, "") != "" {
		return ctx
	}
	if token := strings.TrimSpace(c.Query("token")); token != "" {
		return clients.WithSessionToken(ctx, token)
	}
	return ctx
}

// writeEventStream owns the SSE framing and heartbeat. The caller must have
// already authorized the channel.
func writeEventStream(c *gin.Context, events <-chan []byte, stop func()) {
	defer stop()
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	c.Writer.Flush()

	ticker := time.NewTicker(streamHeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case message, ok := <-events:
			if !ok {
				return
			}
			if _, err := fmt.Fprintf(c.Writer, "data: %s\n\n", message); err != nil {
				return
			}
			c.Writer.Flush()
		case <-ticker.C:
			if _, err := fmt.Fprint(c.Writer, ": keep-alive\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
		}
	}
}
