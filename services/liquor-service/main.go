package main

import (
	"context"
	"database/sql"
	"log"
	"net"
	"net/http"
	"time"

	"ehub/liquor/config"
	"ehub/liquor/dispatchclient"
	"ehub/liquor/grpcserver"
	"ehub/liquor/identityclient"
	"ehub/liquor/services"
	"ehub/liquor/walletclient"
	"ehub/platform/auth"
	liquorpb "ehub/proto/liquor"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"google.golang.org/grpc"
)

var publicMethods = []string{
	"/liquor.LiquorService/ListCategories",
	"/liquor.LiquorService/ListStores",
	"/liquor.LiquorService/ListProducts",
	"/liquor.LiquorService/GetProduct",
}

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
		log.Fatalf("open liquor database: %v", err)
	}
	defer conn.Close()
	if err := conn.Ping(); err != nil {
		log.Fatalf("liquor database unavailable: %v", err)
	}

	identity, err := identityclient.New(cfg.IdentityGRPCAddr)
	if err != nil {
		log.Fatalf("configure identity client: %v", err)
	}
	defer identity.Close()

	wallet, err := walletclient.New(cfg.WalletGRPCAddr)
	if err != nil {
		log.Fatalf("configure wallet client: %v", err)
	}
	defer wallet.Close()

	dispatch, err := dispatchclient.New(cfg.DispatchGRPCAddr)
	if err != nil {
		log.Fatalf("configure dispatch client: %v", err)
	}
	defer dispatch.Close()

	validator, err := auth.NewValidator(cfg.JWTSecret)
	if err != nil {
		log.Fatalf("configure JWT: %v", err)
	}

	svc := services.New(conn, identity, wallet, cfg.OrderHoldMinutes, dispatch)
	grpcServer := grpc.NewServer(grpc.UnaryInterceptor(validator.UnaryInterceptor(publicMethods...)))
	liquorpb.RegisterLiquorServiceServer(grpcServer, grpcserver.New(svc))

	go runReaper(svc)

	grpcListener, err := net.Listen("tcp", ":"+cfg.GRPCPort)
	if err != nil {
		log.Fatalf("listen liquor gRPC: %v", err)
	}
	go func() {
		log.Printf("liquor-service gRPC listening on :%s", cfg.GRPCPort)
		if err := grpcServer.Serve(grpcListener); err != nil {
			log.Fatalf("serve liquor gRPC: %v", err)
		}
	}()

	router := gin.New()
	router.Use(gin.Recovery())
	router.GET("/healthz", func(c *gin.Context) {
		if err := conn.PingContext(c.Request.Context()); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unhealthy"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	log.Printf("liquor-service HTTP listening on :%s", cfg.Port)
	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("serve liquor HTTP: %v", err)
	}
}

func runReaper(svc *services.Service) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		expired, err := svc.ExpirePending(ctx)
		cancel()
		if err != nil {
			log.Printf("liquor order expiry reaper: %v", err)
			continue
		}
		if expired > 0 {
			log.Printf("liquor order expiry reaper released %d order(s)", expired)
		}
	}
}
