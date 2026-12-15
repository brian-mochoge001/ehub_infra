package main

import (
	"context"
	"database/sql"
	"log"
	"net"
	"net/http"
	"time"

	"ehub/identity/authprofile"
	"ehub/identity/config"
	"ehub/identity/grpcserver"
	"ehub/identity/services"
	"ehub/identity/storage"
	"ehub/platform/auth"
	identitypb "ehub/proto/identity"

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
		log.Fatalf("open identity database: %v", err)
	}
	defer conn.Close()
	if err := conn.Ping(); err != nil {
		log.Fatalf("identity database unavailable: %v", err)
	}

	store, err := storage.NewLocal(cfg.EvidenceDir)
	if err != nil {
		log.Fatalf("configure evidence store: %v", err)
	}
	profiles, err := authprofile.New(cfg.AuthGRPCAddr)
	if err != nil {
		log.Fatalf("configure auth profile client: %v", err)
	}
	defer profiles.Close()

	validator, err := auth.NewValidator(cfg.JWTSecret)
	if err != nil {
		log.Fatalf("configure JWT: %v", err)
	}

	svc := services.New(conn, store, cfg.IDPepper, profiles)
	go runEvidenceSweeper(svc)
	grpcServer := grpc.NewServer(grpc.UnaryInterceptor(validator.UnaryInterceptor()))
	identitypb.RegisterIdentityServiceServer(grpcServer, grpcserver.New(svc))

	grpcListener, err := net.Listen("tcp", ":"+cfg.GRPCPort)
	if err != nil {
		log.Fatalf("listen identity gRPC: %v", err)
	}
	go func() {
		log.Printf("identity-service gRPC listening on :%s", cfg.GRPCPort)
		if err := grpcServer.Serve(grpcListener); err != nil {
			log.Fatalf("serve identity gRPC: %v", err)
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

	log.Printf("identity-service HTTP listening on :%s", cfg.Port)
	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("serve identity HTTP: %v", err)
	}
}

func runEvidenceSweeper(svc *services.Service) {
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for range ticker.C {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		expired, err := svc.SweepUnlinkedEvidence(ctx, time.Hour)
		if err != nil {
			log.Printf("identity evidence sweeper: expire unlinked evidence: %v", err)
		} else if expired > 0 {
			log.Printf("identity evidence sweeper expired %d unlinked upload(s)", expired)
		}
		deleted, err := svc.SweepOrphanEvidence(ctx, time.Hour)
		cancel()
		if err != nil {
			log.Printf("identity evidence sweeper: %v", err)
			continue
		}
		if deleted > 0 {
			log.Printf("identity evidence sweeper removed %d orphan file(s)", deleted)
		}
	}
}
