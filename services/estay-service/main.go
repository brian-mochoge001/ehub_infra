package main

import (
	"context"
	"database/sql"
	"log"
	"net"
	"net/http"
	"time"

	"ehub/estay/config"
	"ehub/estay/grpcserver"
	"ehub/estay/handlers"
	"ehub/estay/services"
	"ehub/estay/walletclient"
	"ehub/platform/auth"
	estaypb "ehub/proto/estay"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"google.golang.org/grpc"
)

// publicMethods are the only RPCs served without a session token: discovery and
// availability. Everything else derives its user from the validated token.
var publicMethods = []string{
	"/estay.EstayService/ListAmenities",
	"/estay.EstayService/ListListings",
	"/estay.EstayService/GetListing",
	"/estay.EstayService/GetListingAvailability",
	// The quote is a read-only price preview. It performs no booking and is
	// exposed by the gateway on the public discovery surface, before sign-in.
	"/estay.EstayService/QuoteBooking",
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
		log.Fatalf("open estay database: %v", err)
	}
	defer conn.Close()
	conn.SetMaxOpenConns(20)
	conn.SetMaxIdleConns(5)
	conn.SetConnMaxLifetime(30 * time.Minute)

	startupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := conn.PingContext(startupCtx); err != nil {
		log.Fatalf("estay database is unavailable: %v", err)
	}

	validator, err := auth.NewValidator(cfg.JWTSecret)
	if err != nil {
		log.Fatalf("configure JWT: %v", err)
	}
	merchantDirectory, err := services.NewMerchantDirectory(
		cfg.MerchantGRPCAddr,
		time.Duration(cfg.MerchantTimeoutSec)*time.Second,
	)
	if err != nil {
		log.Fatalf("configure merchant registry: %v", err)
	}
	if merchantDirectory == nil {
		if cfg.GoEnv != "development" {
			log.Fatal("MERCHANT_GRPC_ADDR must be configured outside development")
		}
		log.Print("merchant registry not configured: host linking and publishing will fail closed")
	}
	wallet, err := walletclient.New(cfg.WalletGRPCAddr)
	if err != nil {
		log.Fatalf("configure wallet client: %v", err)
	}
	defer wallet.Close()
	service := services.New(conn, cfg.ServiceFeePercent, wallet, cfg.BookingHoldMinutes, merchantDirectory)

	go serveGRPC(cfg.GRPCPort, validator, service)
	go runStayReaper(service)

	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery())
	router.GET("/api/v1/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "estay"})
	})
	handlers.New(service).Register(router, cfg.JWTSecret)

	log.Printf("estay service listening on :%s", cfg.Port)
	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("run estay service: %v", err)
	}
}

func serveGRPC(port string, validator *auth.Validator, service *services.Service) {
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("could not listen for estay gRPC: %v", err)
	}
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(validator.UnaryInterceptor(publicMethods...)))
	estaypb.RegisterEstayServiceServer(server, grpcserver.New(service))
	log.Printf("estay gRPC service listening on :%s", port)
	if err := server.Serve(listener); err != nil {
		log.Fatalf("serve estay gRPC: %v", err)
	}
}

// runStayReaper closes reservations whose checkout passed. It is housekeeping,
// not a notification or payment trigger, and is safe to run on every replica.
func runStayReaper(service *services.Service) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		count, err := service.CompletePastStays(ctx)
		cancel()
		if err != nil {
			log.Printf("estay stay reaper: %v", err)
			continue
		}
		if count > 0 {
			log.Printf("estay stay reaper: completed %d stay(s)", count)
		}
		ctx, cancel = context.WithTimeout(context.Background(), 30*time.Second)
		expired, err := service.ExpireUnpaidBookings(ctx)
		cancel()
		if err != nil {
			log.Printf("estay booking expiry reaper: %v", err)
			continue
		}
		if expired > 0 {
			log.Printf("estay booking expiry reaper: expired %d unpaid booking(s)", expired)
		}
	}
}
