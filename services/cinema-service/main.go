package main

import (
	"context"
	"database/sql"
	"log"
	"net"
	"net/http"
	"time"

	"ehub/cinema/config"
	"ehub/cinema/grpcserver"
	"ehub/cinema/handlers"
	"ehub/cinema/services"
	"ehub/cinema/walletclient"
	"ehub/platform/auth"
	cinemapb "ehub/proto/cinema"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"google.golang.org/grpc"
)

// publicMethods are the catalogue reads served without a session token. Every
// booking and admin RPC derives its caller from the validated session.
var publicMethods = []string{
	"/cinema.CinemaService/ListMovies",
	"/cinema.CinemaService/GetMovie",
	"/cinema.CinemaService/ListCinemas",
	"/cinema.CinemaService/ListShowtimes",
	"/cinema.CinemaService/GetShowtimeSeats",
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
		log.Fatalf("open cinema database: %v", err)
	}
	defer conn.Close()
	conn.SetMaxOpenConns(20)
	conn.SetMaxIdleConns(5)
	conn.SetConnMaxLifetime(30 * time.Minute)

	startupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := conn.PingContext(startupCtx); err != nil {
		log.Fatalf("cinema database is unavailable: %v", err)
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
	service := services.New(conn, cfg.BookingHoldMinutes, wallet)

	go serveGRPC(cfg.GRPCPort, validator, service)
	go runBookingReaper(service)

	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery())
	router.GET("/api/v1/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "cinema"})
	})
	handlers.New(service).Register(router, cfg.JWTSecret)

	log.Printf("cinema service listening on :%s", cfg.Port)
	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("run cinema service: %v", err)
	}
}

func serveGRPC(port string, validator *auth.Validator, service *services.Service) {
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("could not listen for cinema gRPC: %v", err)
	}
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(validator.UnaryInterceptor(publicMethods...)))
	cinemapb.RegisterCinemaServiceServer(server, grpcserver.New(service))
	log.Printf("cinema gRPC service listening on :%s", port)
	if err := server.Serve(listener); err != nil {
		log.Fatalf("serve cinema gRPC: %v", err)
	}
}

func runBookingReaper(service *services.Service) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		count, err := service.ExpireBookings(ctx)
		cancel()
		if err != nil {
			log.Printf("cinema booking reaper: %v", err)
			continue
		}
		if count > 0 {
			log.Printf("cinema booking reaper: expired %d unpaid hold(s)", count)
		}
	}
}
