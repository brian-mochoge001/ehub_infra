package main

import (
	"context"
	"database/sql"
	"log"
	"net"
	"net/http"
	"time"

	"ehub/food/config"
	"ehub/food/grpcserver"
	"ehub/food/integrations"
	"ehub/food/services"
	"ehub/platform/auth"
	foodpb "ehub/proto/food"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"google.golang.org/grpc"
)

var publicMethods = []string{
	"/food.FoodService/ListRestaurants",
	"/food.FoodService/GetRestaurant",
	"/food.FoodService/ListMenuItems",
	"/food.FoodService/GetMenuItem",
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
		log.Fatalf("open food database: %v", err)
	}
	defer conn.Close()
	conn.SetMaxOpenConns(20)
	conn.SetMaxIdleConns(5)
	conn.SetConnMaxLifetime(30 * time.Minute)

	startupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := conn.PingContext(startupCtx); err != nil {
		log.Fatalf("food database is unavailable: %v", err)
	}
	validator, err := auth.NewValidator(cfg.JWTSecret)
	if err != nil {
		log.Fatalf("configure JWT: %v", err)
	}
	dependencies, err := integrations.New(cfg.WalletGRPCAddr, cfg.DispatchGRPCAddr)
	if err != nil {
		log.Fatalf("configure wallet and dispatch clients: %v", err)
	}
	defer dependencies.Close()
	service := services.New(conn, dependencies, dependencies, time.Duration(cfg.OrderHoldMinutes)*time.Minute)

	go serveGRPC(cfg.GRPCPort, validator, service)
	go runReaper(service)
	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery())
	router.GET("/api/v1/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "food"})
	})
	log.Printf("food service listening on :%s", cfg.Port)
	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("run food service: %v", err)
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
			log.Printf("food order expiry reaper: %v", err)
			continue
		}
		if expired > 0 {
			log.Printf("food order expiry reaper released %d order(s)", expired)
		}
	}
}

func serveGRPC(port string, validator *auth.Validator, service *services.Service) {
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("could not listen for food gRPC: %v", err)
	}
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(validator.UnaryInterceptor(publicMethods...)))
	foodpb.RegisterFoodServiceServer(server, grpcserver.New(service))
	log.Printf("food gRPC service listening on :%s", port)
	if err := server.Serve(listener); err != nil {
		log.Fatalf("serve food gRPC: %v", err)
	}
}
