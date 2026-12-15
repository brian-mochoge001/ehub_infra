package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net"
	"net/http"
	"time"

	"ehub/dispatch/config"
	"ehub/dispatch/db"
	"ehub/dispatch/grpcserver"
	"ehub/dispatch/handlers"
	"ehub/dispatch/services"
	"ehub/platform/auth"
	dispatchpb "ehub/proto/dispatch"

	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
)

type findDriverRequest struct {
	Latitude    *float64 `json:"lat"`
	Longitude   *float64 `json:"lng"`
	ServiceType string   `json:"service_type"`
	VehicleType string   `json:"vehicle_type"`
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	conn, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("open dispatch database: %v", err)
	}
	defer conn.Close()
	conn.SetMaxOpenConns(20)
	conn.SetMaxIdleConns(5)
	conn.SetConnMaxLifetime(30 * time.Minute)

	startupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := conn.PingContext(startupCtx); err != nil {
		log.Fatalf("dispatch database is unavailable: %v", err)
	}

	redisOptions, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		log.Fatalf("parse REDIS_URL: %v", err)
	}
	redisClient := redis.NewClient(redisOptions)
	defer redisClient.Close()
	if err := redisClient.Ping(startupCtx).Err(); err != nil {
		log.Fatalf("dispatch location index is unavailable: %v", err)
	}

	if cfg.GoEnv != "development" && cfg.JWTSecret == "ehub-dev-secret-change-me" {
		log.Fatal("JWT_SECRET must be changed outside development")
	}
	validator, err := auth.NewValidator(cfg.JWTSecret)
	if err != nil {
		log.Fatalf("configure JWT: %v", err)
	}
	locationIndex := services.NewRedisLocationIndex(redisClient)
	reservationStore := services.NewRedisReservationStore(redisClient)
	surgeIndex := services.NewRedisSurgeIndex(redisClient)
	eventPublisher := services.NewRedisEventPublisher(redisClient)
	driverRepository := db.NewDriverRepository(conn)
	locationUpdater := services.NewTrackedLocationUpdater(locationIndex, driverRepository).WithEvents(eventPublisher)
	vehicleCatalogue := services.NewVehicleCatalogue(conn)
	finder := services.NewFinder(locationIndex, driverRepository, vehicleCatalogue)
	offerNotifier := services.NewOfferNotifier(finder, eventPublisher)
	var roadRouter services.Router
	if cfg.OSRMURL != "" {
		roadRouter = services.NewOSRMClient(cfg.OSRMURL, &http.Client{Timeout: cfg.OSRMTimeout})
		finder.WithRouter(roadRouter)
	}
	businessRepository := db.NewBusinessRepository(conn)
	deliveryService := services.NewDeliveryService(conn, finder, vehicleCatalogue, services.DeliveryPolicy{
		RequestTTL:     cfg.DeliveryRequestTTL,
		AcceptTTL:      cfg.DeliveryAcceptTTL,
		AutoConfirmTTL: cfg.DeliveryAutoConfirmTTL,
	}).WithReservations(reservationStore).WithOfferNotifier(offerNotifier)
	rideService := services.NewRideService(conn, vehicleCatalogue, services.RidePolicy{
		RequestTTL: cfg.RideRequestTTL,
		AcceptTTL:  cfg.RideAcceptTTL,
	}).WithReservations(reservationStore).WithSurge(surgeIndex).WithOfferNotifier(offerNotifier)
	if roadRouter != nil {
		rideService.WithRouter(roadRouter)
		deliveryService.WithRouter(roadRouter)
	}
	var placesClient services.PlacesSearch
	switch cfg.PlacesProvider {
	case "photon":
		placesClient = services.NewPhotonClientWithCountry(cfg.PhotonURL, cfg.PhotonCountryCode, nil)
	default:
		placesClient = services.NewGooglePlacesClient(cfg.GooglePlacesAPIKey, nil)
	}
	log.Printf("dispatch places provider: %s; OSRM routing: %t", cfg.PlacesProvider, roadRouter != nil)
	driversHandler := handlers.NewDriversHandler(finder, driverRepository)
	tasksHandler := handlers.NewTasksHandler(driverRepository)
	businessesHandler := handlers.NewBusinessesHandler(businessRepository)
	deliveryRequestsHandler := handlers.NewDeliveryRequestsHandler(deliveryService)
	deliveriesHandler := handlers.NewDeliveriesHandler(deliveryService)
	ridesHandler := handlers.NewRidesHandler(rideService)
	vehiclesHandler := handlers.NewVehiclesHandler(vehicleCatalogue)
	locationHandler := handlers.NewLocationHandler(locationUpdater)
	placesHandler := handlers.NewPlacesHandler(placesClient)
	pricingHandler := handlers.NewPricingHandler(surgeIndex)
	ratingService := services.NewRatingService(conn)
	ratingsHandler := handlers.NewRatingsHandler(ratingService)

	go serveGRPC(cfg.GRPCPort, validator, grpcserver.Config{
		Finder:       finder,
		Locations:    locationUpdater,
		DriverStatus: driverRepository,
		Places:       placesClient,
		Businesses:   businessRepository,
		Deliveries:   deliveryService,
		Tasks:        driverRepository,
		Rides:        rideService,
		Vehicles:     vehicleCatalogue,
		Ratings:      ratingService,
		Router:       roadRouter,
		Surge:        surgeIndex,
	})

	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery())
	router.GET("/api/v1/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "dispatch"})
	})
	router.POST("/api/v1/dispatch/estimate-fare", pricingHandler.EstimateFare)
	router.POST("/api/v1/dispatch/estimate-delivery-fare", pricingHandler.EstimateDeliveryFare)
	router.GET("/api/v1/dispatch/places/autocomplete", placesHandler.Autocomplete)
	router.GET("/api/v1/dispatch/places/:placeID", placesHandler.GetPlace)
	router.GET("/api/v1/dispatch/nearby-drivers", driversHandler.Nearby)
	router.GET("/api/v1/dispatch/vehicle-types", vehiclesHandler.List)
	router.GET("/api/v1/dispatch/nearby-businesses", businessesHandler.Nearby)
	router.POST("/api/v1/dispatch/delivery-requests", handlers.RequireSession(cfg.JWTSecret), deliveryRequestsHandler.Request)
	router.GET("/api/v1/dispatch/deliveries/:deliveryID", handlers.RequireSession(cfg.JWTSecret), deliveriesHandler.Get)
	router.POST("/api/v1/dispatch/deliveries/:deliveryID/cancel", handlers.RequireSession(cfg.JWTSecret), deliveriesHandler.Cancel)
	// The merchant confirms a packed basket; the service checks they own it or
	// are active staff.
	router.POST("/api/v1/dispatch/deliveries/:deliveryID/ready", handlers.RequireSession(cfg.JWTSecret), deliveriesHandler.Ready)
	// The cashier verifies the pickup photo and releases the order, or rejects
	// the photo and asks the courier to retake it.
	router.POST("/api/v1/dispatch/deliveries/:deliveryID/release", handlers.RequireSession(cfg.JWTSecret), deliveriesHandler.Release)
	router.POST("/api/v1/dispatch/deliveries/:deliveryID/reject-pickup", handlers.RequireSession(cfg.JWTSecret), deliveriesHandler.RejectPickup)
	// The customer confirms receipt after the courier's dropoff photo.
	router.POST("/api/v1/dispatch/deliveries/:deliveryID/confirm", handlers.RequireSession(cfg.JWTSecret), deliveriesHandler.Confirm)
	// The merchant's queue: every delivery for a business the caller manages.
	router.GET("/api/v1/dispatch/merchant/deliveries", handlers.RequireSession(cfg.JWTSecret), deliveriesHandler.MerchantDeliveries)
	// The customer tracks one checkout group's courier tasks.
	router.GET("/api/v1/dispatch/orders/:orderID/deliveries", handlers.RequireSession(cfg.JWTSecret), deliveriesHandler.OrderDeliveries)
	router.POST("/api/v1/dispatch/trips", handlers.RequireSession(cfg.JWTSecret), ridesHandler.Create)
	router.GET("/api/v1/dispatch/trips/:tripID", handlers.RequireSession(cfg.JWTSecret), ridesHandler.Get)
	router.POST("/api/v1/dispatch/trips/:tripID/cancel", handlers.RequireSession(cfg.JWTSecret), ridesHandler.Cancel)
	router.GET("/api/v1/dispatch/ride-history", handlers.RequireSession(cfg.JWTSecret), ridesHandler.History)
	// Ratings: either party of a finished job leaves a 1-5 score and a
	// complaint/compliment. Anyone may read a person's reputation summary.
	router.POST("/api/v1/dispatch/trips/:tripID/rating", handlers.RequireSession(cfg.JWTSecret), ratingsHandler.RateTrip)
	router.GET("/api/v1/dispatch/trips/:tripID/ratings", handlers.RequireSession(cfg.JWTSecret), ratingsHandler.ListTripRatings)
	router.POST("/api/v1/dispatch/deliveries/:deliveryID/rating", handlers.RequireSession(cfg.JWTSecret), ratingsHandler.RateDelivery)
	router.GET("/api/v1/dispatch/deliveries/:deliveryID/ratings", handlers.RequireSession(cfg.JWTSecret), ratingsHandler.ListDeliveryRatings)
	router.GET("/api/v1/dispatch/ratings/summary", handlers.RequireSession(cfg.JWTSecret), ratingsHandler.Summary)
	router.POST("/api/v1/dispatch/find-driver", func(c *gin.Context) {
		var request findDriverRequest
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid location request"})
			return
		}
		if request.Latitude == nil || request.Longitude == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "lat and lng are required"})
			return
		}
		match, err := finder.FindDriver(c.Request.Context(), services.Location{
			Latitude: *request.Latitude, Longitude: *request.Longitude,
		}, request.ServiceType, request.VehicleType)
		if err != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(err, services.ErrInvalidLocation) || errors.Is(err, services.ErrUnknownVehicleType) {
				status = http.StatusBadRequest
			}
			c.JSON(status, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, match)
	})
	secured := router.Group("/api/v1/dispatch", handlers.RequireDriverSession(cfg.JWTSecret))
	secured.PUT("/driver/location", locationHandler.Update)
	secured.PUT("/driver/status", driversHandler.SetAvailability)
	secured.GET("/driver/tasks", tasksHandler.List)
	secured.GET("/ride-requests", ridesHandler.Requests)
	secured.POST("/trips/:tripID/accept", ridesHandler.Accept)
	secured.POST("/trips/:tripID/decline", ridesHandler.Decline)
	secured.POST("/trips/:tripID/start", ridesHandler.Start)
	secured.POST("/trips/:tripID/complete", ridesHandler.Complete)
	secured.GET("/delivery-requests", deliveriesHandler.Requests)
	secured.GET("/delivery-history", deliveriesHandler.History)
	secured.POST("/deliveries/:deliveryID/accept", deliveriesHandler.Accept)
	secured.POST("/deliveries/:deliveryID/decline", deliveriesHandler.Decline)
	secured.POST("/deliveries/:deliveryID/pickup", deliveriesHandler.PickUp)
	secured.POST("/deliveries/:deliveryID/complete", deliveriesHandler.Complete)

	// Expire aged-out offers, release stale accepts, and confirm soft-completed
	// deliveries. Every replica may run these: the sweepers lock rows with SKIP
	// LOCKED.
	go runDeliveryReaper(deliveryService, cfg.DeliveryReaperInterval)
	go runRideReaper(rideService, cfg.RideReaperInterval)

	log.Printf("dispatch service listening on :%s", cfg.Port)
	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("run dispatch service: %v", err)
	}
}

// runDeliveryReaper expires aged-out requests, re-offers stale accepts, and
// auto-confirms soft-completed orders. Every replica may run it: ExpireStale
// locks rows with SKIP LOCKED, so concurrent sweepers cannot double-process a
// delivery.
func runDeliveryReaper(service *services.DeliveryService, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		expired, reopened, confirmed, err := service.ExpireStale(ctx)
		cancel()
		if err != nil {
			log.Printf("delivery reaper: %v", err)
			continue
		}
		if expired > 0 || reopened > 0 || confirmed > 0 {
			log.Printf("delivery reaper: expired %d request(s), re-offered %d stale accept(s), auto-confirmed %d delivered order(s)",
				expired, reopened, confirmed)
		}
	}
}

// runRideReaper expires aged-out ride requests and releases accepted trips whose
// driver never started. Like the delivery reaper it is replica-safe.
func runRideReaper(service *services.RideService, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		expired, reopened, err := service.ExpireStale(ctx)
		cancel()
		if err != nil {
			log.Printf("ride reaper: %v", err)
			continue
		}
		if expired > 0 || reopened > 0 {
			log.Printf("ride reaper: expired %d request(s), re-offered %d stale accept(s)", expired, reopened)
		}
	}
}

// serveGRPC runs the gRPC front-end alongside the HTTP API. Discovery, places
// and nearby-business RPCs are public; driver mutations, delivery requests and
// driver tasks require a session token (and the driver role where relevant).
func serveGRPC(port string, validator *auth.Validator, cfg grpcserver.Config) {
	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("could not listen for gRPC: %v", err)
	}
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(validator.UnaryInterceptor(
		"/dispatch.DispatchService/FindDriver",
		"/dispatch.DispatchService/NearbyDrivers",
		"/dispatch.DispatchService/ListVehicleTypes",
		"/dispatch.DispatchService/EstimateFare",
		"/dispatch.DispatchService/EstimateDeliveryFare",
		"/dispatch.DispatchService/GetRoute",
		"/dispatch.DispatchService/AutocompletePlaces",
		"/dispatch.DispatchService/GetPlace",
		"/dispatch.DispatchService/NearbyBusinesses",
	)))
	dispatchpb.RegisterDispatchServiceServer(server, grpcserver.New(cfg))
	log.Printf("dispatch gRPC service listening on :%s", port)
	if err := server.Serve(lis); err != nil {
		log.Fatalf("serve dispatch gRPC: %v", err)
	}
}
