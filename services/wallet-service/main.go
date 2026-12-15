package main

import (
	"database/sql"
	"log"
	"net"

	"ehub/platform/auth"
	walletpb "ehub/proto/wallet"
	"ehub/wallet/config"
	"ehub/wallet/db"
	"ehub/wallet/grpcserver"
	"ehub/wallet/handlers"
	"ehub/wallet/services"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"go.uber.org/zap"
	"google.golang.org/grpc"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}
	if cfg.DatabaseURL == "" {
		log.Fatal("DATABASE_URL must be configured")
	}
	if cfg.GoEnv != "development" && cfg.JWTSecret == "ehub-dev-secret-change-me" {
		log.Fatal("JWT_SECRET must be changed outside development")
	}

	conn, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("open wallet database: %v", err)
	}
	defer conn.Close()
	if err := conn.Ping(); err != nil {
		log.Fatalf("wallet database is unavailable: %v", err)
	}
	// wallet-service owns the `wallet` schema; its queries are unqualified and
	// rely on the ehub_wallet role's search_path (see infra/db/contracts.sql).
	var walletTable sql.NullString
	if err := conn.QueryRow(`SELECT to_regclass('wallet.wallet_accounts')`).Scan(&walletTable); err != nil || !walletTable.Valid {
		log.Fatal("wallet schema is missing; connect with the ehub_wallet role (DATABASE_URL) and apply migrations/001_wallet.sql")
	}

	validator, err := auth.NewValidator(cfg.JWTSecret)
	if err != nil {
		log.Fatalf("configure JWT: %v", err)
	}

	logger, _ := zap.NewDevelopment()
	defer logger.Sync()
	sugar := logger.Sugar()

	store := db.NewPostgresStore(conn)
	walletService := services.NewWalletService(store)
	darajaClient := services.NewDarajaClient(cfg)
	walletHandler := handlers.NewWalletHandler(walletService, darajaClient)

	go serveGRPC(cfg.GRPCPort, walletService, walletHandler, validator, sugar)

	r := gin.Default()
	api := r.Group("/api/v1")
	{
		api.GET("/health", func(c *gin.Context) {
			c.JSON(200, gin.H{"status": "ok"})
		})
		callbacks := api.Group("/wallet/daraja", handlers.RequireCallbackToken(cfg.Daraja.CallbackToken))
		callbacks.POST("/stk/callback", walletHandler.HandleTopUpCallback)
		callbacks.POST("/b2c/result", walletHandler.HandleB2CResult)
		callbacks.POST("/b2c/timeout", walletHandler.HandleB2CTimeout)
		secured := api.Group("/wallet", handlers.RequireSession(cfg.JWTSecret))
		secured.POST("/accounts", walletHandler.CreateWallet)
		secured.GET("/balance", walletHandler.GetBalance)
		secured.POST("/topup/init", walletHandler.InitTopUp)
		secured.POST("/payout/request", walletHandler.RequestPayout)
		secured.GET("/transactions", walletHandler.ListTransactions)
	}

	sugar.Infof("wallet service running on :%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		sugar.Fatalw("failed to start wallet service", "error", err)
	}
}

// serveGRPC runs the gRPC front-end alongside the HTTP API. Every RPC requires a
// valid session token; the wallet exposes no public gRPC methods.
func serveGRPC(port string, walletService *services.WalletService, walletHandler *handlers.WalletHandler, validator *auth.Validator, sugar *zap.SugaredLogger) {
	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		sugar.Fatalw("could not listen for gRPC", "error", err)
	}
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(validator.UnaryInterceptor()))
	walletpb.RegisterWalletServiceServer(server, grpcserver.New(walletService, walletHandler))
	sugar.Infof("wallet gRPC service running on :%s", port)
	if err := server.Serve(lis); err != nil {
		sugar.Fatalw("could not serve gRPC", "error", err)
	}
}
