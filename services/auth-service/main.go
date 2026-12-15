package main

import (
	"context"
	"database/sql"
	"net"

	"ehub/auth/config"
	"ehub/auth/db"
	"ehub/auth/grpcserver"
	"ehub/auth/handlers"
	"ehub/auth/utils"
	authpb "ehub/proto/auth"

	firebase "firebase.google.com/go/v4"
	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"go.uber.org/zap"
	"google.golang.org/api/option"
	"google.golang.org/grpc"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	utils.SetJWTSecret(cfg.JWTSecret)

	logger, _ := zap.NewDevelopment()
	defer logger.Sync()
	sugar := logger.Sugar()

	if cfg.DatabaseURL == "" {
		sugar.Fatal("DATABASE_URL must be set")
	}
	if cfg.GoEnv != "development" && cfg.JWTSecret == "ehub-dev-secret-change-me" {
		sugar.Fatal("JWT_SECRET must be changed outside development")
	}

	conn, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		sugar.Fatalw("Cannot connect to database", "error", err)
	}
	defer conn.Close()

	if err := conn.Ping(); err != nil {
		sugar.Fatalw("Database is not reachable", "error", err)
	}

	var opts []option.ClientOption
	if cfg.FirebaseServiceAccountPath != "" {
		opts = append(opts, option.WithCredentialsFile(cfg.FirebaseServiceAccountPath))
	}

	app, err := firebase.NewApp(context.Background(), nil, opts...)
	if err != nil {
		sugar.Fatalw("error initializing app", "error", err)
	}
	authClient, err := app.Auth(context.Background())
	if err != nil {
		sugar.Fatalw("error getting Auth client", "error", err)
	}

	queries := db.New(conn)
	authHandler := handlers.NewAuthHandler(queries, conn, authClient)

	go serveGRPC(cfg.GRPCPort, authHandler, sugar)

	r := gin.Default()
	api := r.Group("/api/v1/auth")
	{
		api.POST("/sync", authHandler.SyncUser)
		api.POST("/logout", authHandler.Logout)
		api.GET("/health", func(c *gin.Context) {
			c.JSON(200, gin.H{"status": "ok"})
		})
	}

	sugar.Infof("Auth service running on :%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		sugar.Fatalw("could not start server", "error", err)
	}
}

// serveGRPC runs the gRPC front-end alongside the HTTP API so both transports
// expose identical behaviour while the ecosystem migrates to modular services.
// The auth service is the token issuer, so its RPCs (SyncUser, ValidateToken)
// are intentionally served without a session token.
func serveGRPC(port string, handler *handlers.AuthHandler, sugar *zap.SugaredLogger) {
	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		sugar.Fatalw("could not listen for gRPC", "error", err)
	}
	server := grpc.NewServer()
	authpb.RegisterAuthServiceServer(server, grpcserver.New(handler))
	sugar.Infof("Auth gRPC service running on :%s", port)
	if err := server.Serve(lis); err != nil {
		sugar.Fatalw("could not serve gRPC", "error", err)
	}
}
