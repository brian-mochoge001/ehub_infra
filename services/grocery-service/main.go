package main

import (
	"context"
	"database/sql"
	"log"
	"net"
	"net/http"
	"time"

	"ehub/grocery/config"
	"ehub/grocery/grpcserver"
	"ehub/grocery/services"
	"ehub/grocery/walletclient"
	"ehub/platform/auth"
	grocerypb "ehub/proto/grocery"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"google.golang.org/grpc"
)

var publicMethods = []string{
	"/grocery.GroceryService/ListStores",
	"/grocery.GroceryService/GetStore",
	"/grocery.GroceryService/ListProducts",
	"/grocery.GroceryService/GetProduct",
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
		log.Fatalf("open grocery database: %v", err)
	}
	defer conn.Close()
	conn.SetMaxOpenConns(20)
	conn.SetMaxIdleConns(5)
	conn.SetConnMaxLifetime(30 * time.Minute)

	startupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := conn.PingContext(startupCtx); err != nil {
		log.Fatalf("grocery database is unavailable: %v", err)
	}
	validator, err := auth.NewValidator(cfg.JWTSecret)
	if err != nil {
		log.Fatalf("configure JWT: %v", err)
	}
	wallet, err := walletclient.New(cfg.WalletGRPCAddr)
	if err != nil {
		log.Fatalf("configure wallet client: %v", err)
	}
	defer wallet.Close()
	service := services.New(conn, wallet, cfg.OrderHoldMinutes)

	go serveGRPC(cfg.GRPCPort, validator, service)
	go runReaper(service)
	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery())
	router.GET("/api/v1/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "grocery"})
	})
	log.Printf("grocery service listening on :%s", cfg.Port)
	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("run grocery service: %v", err)
	}
}

func runReaper(service *services.Service) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		expired, err := service.ExpirePending(ctx)
		cancel()
		if err != nil {
			log.Printf("grocery order expiry reaper: %v", err)
			continue
		}
		if expired > 0 {
			log.Printf("grocery order expiry reaper released %d order(s)", expired)
		}
	}
}

func serveGRPC(port string, validator *auth.Validator, service *services.Service) {
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("could not listen for grocery gRPC: %v", err)
	}
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(validator.UnaryInterceptor(publicMethods...)))
	grocerypb.RegisterGroceryServiceServer(server, grpcserver.New(service))
	log.Printf("grocery gRPC service listening on :%s", port)
	if err := server.Serve(listener); err != nil {
		log.Fatalf("serve grocery gRPC: %v", err)
	}
}
