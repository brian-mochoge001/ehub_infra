// Package handlers implements the HTTP/JSON API of services/gateway. Each
// handler translates a request into a gRPC call against the owning service; the
// gateway holds no business logic or database of its own.
package handlers

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"

	"ehub/clients"
	"ehub/gateway/eventstream"
	"ehub/platform/auth"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// Gateway routes HTTP requests onto the gRPC services.
type Gateway struct {
	clients          *clients.Clients
	discoveryLimiter gin.HandlerFunc
	authLimiter      gin.HandlerFunc
	realtime         eventstream.Broker
}

func New(clients *clients.Clients) *Gateway {
	return &Gateway{clients: clients}
}

// WithRateLimiters adds the optional public-route quotas. The handlers package
// stays independent of Redis; main builds the middleware and passes it in.
func (g *Gateway) WithRateLimiters(discovery, auth gin.HandlerFunc) *Gateway {
	g.discoveryLimiter = discovery
	g.authLimiter = auth
	return g
}

// WithRealtime adds the Redis Pub/Sub broker used by the SSE streams. It is
// optional: without it the stream endpoints return 503 and clients keep polling.
func (g *Gateway) WithRealtime(broker eventstream.Broker) *Gateway {
	g.realtime = broker
	return g
}

var (
	protoMarshaller   = protojson.MarshalOptions{UseProtoNames: true}
	protoUnmarshaller = protojson.UnmarshalOptions{DiscardUnknown: true}
)

// bindProto decodes a JSON request body into a protobuf message, using the same
// field names as the contract. An empty body is accepted.
func bindProto(c *gin.Context, msg proto.Message) bool {
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeProblem(c, http.StatusBadRequest, "could not read request body")
		return false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return true
	}
	if err := protoUnmarshaller.Unmarshal(raw, msg); err != nil {
		writeProblem(c, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

// writeProto renders a protobuf message as JSON using proto field names.
func writeProto(c *gin.Context, code int, msg proto.Message) {
	raw, err := protoMarshaller.Marshal(msg)
	if err != nil {
		writeProblem(c, http.StatusInternalServerError, "could not encode response")
		return
	}
	c.Data(code, "application/json; charset=utf-8", raw)
}

func writeProblem(c *gin.Context, code int, message string) {
	c.JSON(code, gin.H{"error": message})
}

// writeGRPCError maps a gRPC status onto an HTTP response.
func writeGRPCError(c *gin.Context, err error) {
	st, ok := status.FromError(err)
	if !ok {
		writeProblem(c, http.StatusInternalServerError, "internal error")
		return
	}
	writeProblem(c, httpStatusFor(st.Code()), st.Message())
}

func httpStatusFor(code codes.Code) int {
	switch code {
	case codes.OK:
		return http.StatusOK
	case codes.InvalidArgument, codes.OutOfRange:
		return http.StatusBadRequest
	case codes.Unauthenticated:
		return http.StatusUnauthorized
	case codes.PermissionDenied:
		return http.StatusForbidden
	case codes.NotFound:
		return http.StatusNotFound
	case codes.AlreadyExists, codes.Aborted:
		return http.StatusConflict
	case codes.FailedPrecondition:
		return http.StatusPreconditionFailed
	case codes.ResourceExhausted:
		return http.StatusTooManyRequests
	case codes.Unimplemented:
		return http.StatusNotImplemented
	case codes.Unavailable:
		return http.StatusServiceUnavailable
	case codes.DeadlineExceeded:
		return http.StatusGatewayTimeout
	default:
		return http.StatusInternalServerError
	}
}

// userID returns the authenticated user id recorded by the auth middleware.
func userID(c *gin.Context) string {
	return c.GetString(auth.GinContextUserID)
}

func parseFloat(raw string) float64 {
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return 0
	}
	return value
}

func parseInt(raw string, fallback int) int {
	if strings.TrimSpace(raw) == "" {
		return fallback
	}
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return value
}

func parseBool(raw string) bool {
	value, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return value
}

// parseList accepts repeated query values or one comma-separated value.
func parseList(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}
