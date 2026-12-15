package main

import (
	"database/sql"
	"log"
	"net"
	"net/http"

	"ehub/fulfillment/config"
	"ehub/fulfillment/db"
	"ehub/fulfillment/grpcserver"
	"ehub/fulfillment/handlers"
	"ehub/platform/auth"
	fulfillmentpb "ehub/proto/fulfillment"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"google.golang.org/grpc"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if cfg.GoEnv != "development" && cfg.JWTSecret == "ehub-dev-secret-change-me" {
		log.Fatal("JWT_SECRET must be changed outside development")
	}

	conn, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("open fulfillment database: %v", err)
	}
	defer conn.Close()
	if err := conn.Ping(); err != nil {
		log.Fatalf("fulfillment database is unavailable: %v", err)
	}

	validator, err := auth.NewValidator(cfg.JWTSecret)
	if err != nil {
		log.Fatalf("configure JWT: %v", err)
	}

	store := db.NewStore(conn)
	fulfillmentHandler := handlers.NewFulfillmentHandler(store)

	go serveGRPC(cfg.GRPCPort, store, validator)

	r := gin.Default()
	r.GET("/api/v1/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "fulfillment"})
	})

	secured := r.Group("/api/v1/fulfillment", handlers.RequireSession(cfg.JWTSecret))
	secured.GET("/orders/:id/status", fulfillmentHandler.GetOrderStatus)
	secured.POST("/orders/:id/assign-driver", fulfillmentHandler.AssignDriver)
	secured.POST("/orders/:id/status", fulfillmentHandler.UpdateStatus)

	log.Printf("fulfillment service listening on :%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatalf("run fulfillment service: %v", err)
	}
}

// serveGRPC runs the gRPC front-end alongside the HTTP API. Every RPC requires a
// valid session token; the fulfillment service exposes no public gRPC methods.
func serveGRPC(port string, store *db.Store, validator *auth.Validator) {
	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("could not listen for gRPC: %v", err)
	}
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(validator.UnaryInterceptor()))
	fulfillmentpb.RegisterFulfillmentServiceServer(server, grpcserver.New(store))
	log.Printf("fulfillment gRPC service listening on :%s", port)
	if err := server.Serve(lis); err != nil {
		log.Fatalf("serve fulfillment gRPC: %v", err)
	}
}
