package main

import (
	"database/sql"
	"log"
	"net"

	"ehub/merchant/config"
	"ehub/merchant/grpcserver"
	"ehub/merchant/handlers"
	"ehub/merchant/services"
	"ehub/platform/auth"
	merchantpb "ehub/proto/merchant"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"go.uber.org/zap"
	"google.golang.org/grpc"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	if cfg.DatabaseURL == "" {
		log.Fatal("DATABASE_URL must be configured")
	}

	conn, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("open merchant database: %v", err)
	}
	defer conn.Close()

	if err := conn.Ping(); err != nil {
		log.Fatalf("merchant database unavailable: %v", err)
	}

	validator, err := auth.NewValidator(cfg.JWTSecret)
	if err != nil {
		log.Fatalf("configure JWT: %v", err)
	}

	logger, _ := zap.NewDevelopment()
	defer logger.Sync()
	sugar := logger.Sugar()

	merchantService := services.NewMerchantService(conn)
	merchantHandler := handlers.NewMerchantHandler(merchantService)

	go serveGRPC(cfg.GRPCPort, merchantService, validator, sugar)

	r := gin.Default()
	api := r.Group("/api/v1")
	{
		api.GET("/health", func(c *gin.Context) {
			c.JSON(200, gin.H{"status": "ok", "service": "merchant-service"})
		})

		secured := api.Group("/merchants", handlers.RequireSession(cfg.JWTSecret))
		{
			secured.POST("", merchantHandler.RegisterMerchant)
			secured.GET("/me", merchantHandler.ListMyMerchants)
			secured.GET("/:id", merchantHandler.GetMerchant)
			secured.GET("/:id/manage", merchantHandler.GetManagedMerchant)
			secured.POST("/:id/capabilities", merchantHandler.EnrollCapability)
			secured.GET("/:id/capabilities", merchantHandler.ListCapabilities)
			secured.POST("/:id/documents", merchantHandler.AddDocument)
			secured.GET("/:id/documents", merchantHandler.ListDocuments)
			secured.POST("/:id/verification/submit", merchantHandler.SubmitVerification)
			secured.POST("/:id/staff", merchantHandler.InviteStaff)
			secured.GET("/:id/staff", merchantHandler.ListStaff)
			secured.PUT("/:id/staff/:staffId", merchantHandler.UpdateStaff)
		}

		staff := api.Group("/staff", handlers.RequireSession(cfg.JWTSecret))
		{
			staff.POST("/invitations/accept", merchantHandler.AcceptStaffInvitation)
		}

		admin := api.Group("", handlers.RequireSession(cfg.JWTSecret), auth.GinRequireRole("admin", "executive_admin"))
		{
			admin.PUT("/merchants/:id/capabilities/:serviceType/status", merchantHandler.UpdateCapabilityStatus)
			admin.PUT("/merchants/:id/status", merchantHandler.UpdateStatus)
			admin.GET("/verification/queue", merchantHandler.ListVerificationQueue)
			admin.GET("/verification/:id", merchantHandler.GetVerificationReview)
			admin.POST("/verification/:id/documents/:documentId/review", merchantHandler.ReviewDocument)
		}
	}

	sugar.Infof("merchant-service running on :%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		sugar.Fatalw("failed to start merchant-service", "error", err)
	}
}

func serveGRPC(port string, merchantService *services.MerchantService, validator *auth.Validator, sugar *zap.SugaredLogger) {
	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		sugar.Fatalw("could not listen for gRPC", "error", err)
	}
	// The gateway's public storefront read forwards no session. Every other RPC
	// requires one; the gateway strips owner/contact fields from this response.
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(validator.UnaryInterceptor(
		"/merchant.MerchantService/GetMerchant",
	)))
	merchantpb.RegisterMerchantServiceServer(server, grpcserver.New(merchantService))
	sugar.Infof("merchant gRPC service running on :%s", port)
	if err := server.Serve(lis); err != nil {
		sugar.Fatalw("could not serve gRPC", "error", err)
	}
}
