package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"time"

	"ehub/platform/auth"
	travelpb "ehub/proto/travel"
	"ehub/travel/config"
	"ehub/travel/grpcserver"
	"ehub/travel/services"
	"ehub/travel/walletclient"

	_ "github.com/lib/pq"
	"google.golang.org/grpc"
)

var publicMethods = []string{
	"/travel.ScheduledTravelService/ListTrips",
	"/travel.ScheduledTravelService/GetTripSeats",
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if cfg.GoEnv != "development" && cfg.JWTSecret == "ehub-dev-secret-change-me" {
		log.Fatal("JWT_SECRET must be changed outside development")
	}

	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("open travel database: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	startupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(startupCtx); err != nil {
		log.Fatalf("travel database is unavailable: %v", err)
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
	service := services.New(db, cfg.BookingHoldMinutes, wallet)
	go serveGRPC(cfg.GRPCPort, validator, service)
	go runBookingReaper(service)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok", "service": "travel"}); err != nil {
			log.Printf("write travel health response: %v", err)
		}
	})
	log.Printf("scheduled travel service listening on :%s", cfg.Port)
	if err := http.ListenAndServe(":"+cfg.Port, mux); err != nil {
		log.Fatalf("run scheduled travel service: %v", err)
	}
}

func serveGRPC(port string, validator *auth.Validator, service *services.Service) {
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("could not listen for travel gRPC: %v", err)
	}
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(validator.UnaryInterceptor(publicMethods...)))
	travelpb.RegisterScheduledTravelServiceServer(server, grpcserver.New(service))
	log.Printf("scheduled travel gRPC service listening on :%s", port)
	if err := server.Serve(listener); err != nil {
		log.Fatalf("serve scheduled travel gRPC: %v", err)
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
			log.Printf("travel booking reaper: %v", err)
			continue
		}
		if count > 0 {
			log.Printf("travel booking reaper: expired %d unpaid hold(s)", count)
		}
	}
}
