package handlers

import (
	"ehub/platform/auth"

	"github.com/gin-gonic/gin"
)

// Register wires the gateway routes onto api. Public routes are served as-is;
// everything else requires a valid session token, and dispatch mutations
// additionally require the driver role.
func (g *Gateway) Register(api *gin.RouterGroup, validator *auth.Validator) {
	// Public auth has a tighter budget than discovery: it is the endpoint an
	// unauthenticated client can hammer to create sessions.
	authPublic := api.Group("")
	if g.authLimiter != nil {
		authPublic.Use(g.authLimiter)
	}
	authPublic.POST("/auth/sync", g.SyncUser)
	authPublic.POST("/auth/validate", g.ValidateToken)

	// Public discovery: the gateway applies a per-IP fixed-window quota before
	// the request reaches the owning service.
	public := api.Group("")
	if g.discoveryLimiter != nil {
		public.Use(g.discoveryLimiter)
	}
	public.POST("/dispatch/find-driver", g.FindDriver)
	public.GET("/dispatch/estimate-fare", g.EstimateFare)
	public.GET("/dispatch/route", g.GetRoute)
	public.GET("/dispatch/delivery-fare", g.EstimateDeliveryFare)
	public.GET("/dispatch/nearby-drivers", g.NearbyDrivers)
	public.GET("/dispatch/vehicle-types", g.ListVehicleTypes)
	public.GET("/dispatch/nearby-businesses", g.NearbyBusinesses)
	public.GET("/dispatch/places/autocomplete", g.AutocompletePlaces)
	public.GET("/dispatch/place/:id", g.GetPlace)
	public.GET("/marketplace/products", g.ListProducts)
	public.GET("/marketplace/products/:id", g.GetProduct)
	public.GET("/marketplace/categories", g.ListCategories)
	public.GET("/marketplace/brands", g.ListBrands)
	public.GET("/marketplace/models", g.ListModels)
	public.GET("/marketplace/listings", g.ListListings)
	public.GET("/marketplace/listings/:id", g.GetListing)
	// Estay discovery: amenities, published stays, details and availability.
	public.GET("/estay/amenities", g.ListAmenities)
	public.GET("/estay/listings", g.ListStayListings)
	public.GET("/estay/listings/:id", g.GetStayListing)
	public.GET("/estay/listings/:id/availability", g.GetListingAvailability)
	public.GET("/estay/listings/:id/quote", g.QuoteStayBooking)
	// Cinema catalogue: films, venues, screenings and the live seat map.
	public.GET("/cinema/movies", g.ListCinemaMovies)
	public.GET("/cinema/movies/:id", g.GetCinemaMovie)
	public.GET("/cinema/cinemas", g.ListCinemas)
	public.GET("/cinema/showtimes", g.ListCinemaShowtimes)
	public.GET("/cinema/showtimes/:id/seats", g.GetCinemaSeats)
	// Scheduled buses and flights use fixed routes and provider-owned seat maps.
	public.GET("/travel/trips", g.ListTravelTrips)
	public.GET("/travel/trips/:id/seats", g.GetTravelTripSeats)
	// Food and grocery catalogue reads are owned by their extracted services.
	public.GET("/food/restaurants", g.ListFoodRestaurants)
	public.GET("/food/restaurants/:id", g.GetFoodRestaurant)
	public.GET("/food/menu-items", g.ListFoodMenuItems)
	public.GET("/food/menu-items/:id", g.GetFoodMenuItem)
	public.GET("/grocery/stores", g.ListGroceryStores)
	public.GET("/grocery/stores/:id", g.GetGroceryStore)
	public.GET("/grocery/products", g.ListGroceryProducts)
	public.GET("/grocery/products/:id", g.GetGroceryProduct)
	// eLiquor catalogue. Ordering is gated by identity verification.
	public.GET("/liquor/categories", g.ListLiquorCategories)
	public.GET("/liquor/stores", g.ListLiquorStores)
	public.GET("/liquor/products", g.ListLiquorProducts)
	public.GET("/liquor/products/:id", g.GetLiquorProduct)
	public.GET("/merchants/:id", g.GetMerchant)

	// Secured: any authenticated user.
	secured := api.Group("", validator.GinMiddleware())
	secured.GET("/me/home", g.Home)
	secured.GET("/auth/profile", g.GetProfile)
	secured.PUT("/auth/profile", g.UpdateProfile)
	// Self-service account deletion: purge identity evidence, then anonymize the
	// auth account and remove its roles. Requires the DELETE confirmation body.
	secured.DELETE("/account", g.DeleteMyAccount)
	// National-ID verification: upload private evidence, submit it for review,
	// read the result, cancel, or delete the caller's identity record.
	secured.POST("/identity/evidence", g.UploadIdentityEvidence)
	secured.POST("/identity/verifications", g.SubmitIdentityVerification)
	secured.GET("/identity/me", g.GetMyIdentityVerification)
	secured.GET("/identity/eligibility", g.GetIdentityEligibility)
	secured.POST("/identity/verifications/cancel", g.CancelMyIdentityVerification)
	secured.DELETE("/identity/me", g.DeleteMyIdentity)
	// Grocery checkout drafts reserve inventory until payment, cancellation or expiry.
	secured.POST("/grocery/orders", g.CreateGroceryOrder)
	secured.GET("/grocery/orders", g.ListMyGroceryOrders)
	secured.GET("/grocery/orders/:id", g.GetGroceryOrder)
	secured.POST("/grocery/orders/:id/pay", g.PayGroceryOrder)
	secured.POST("/grocery/orders/:id/cancel", g.CancelGroceryOrder)
	// eFood checkout holds menu stock until payment, cancellation or expiry.
	secured.POST("/food/orders", g.CreateFoodOrder)
	secured.GET("/food/orders", g.ListMyFoodOrders)
	secured.GET("/food/orders/:id", g.GetFoodOrder)
	secured.POST("/food/orders/:id/pay", g.PayFoodOrder)
	secured.POST("/food/orders/:id/cancel", g.CancelFoodOrder)
	// eLiquor checkout, wallet payment and retryable paid-order dispatch.
	secured.POST("/liquor/orders", g.CreateLiquorOrder)
	secured.GET("/liquor/orders", g.ListMyLiquorOrders)
	secured.GET("/liquor/orders/:id", g.GetLiquorOrder)
	secured.POST("/liquor/orders/:id/pay", g.PayLiquorOrder)
	secured.POST("/liquor/orders/:id/dispatch", g.RequestLiquorOrderDelivery)
	secured.POST("/liquor/orders/:id/cancel", g.CancelLiquorOrder)
	secured.GET("/wallet/balance", g.WalletBalance)
	secured.POST("/wallet/accounts", g.CreateWallet)
	secured.POST("/wallet/topup", g.WalletTopUp)
	secured.POST("/wallet/payout", g.WalletPayout)
	secured.GET("/wallet/transactions", g.WalletTransactions)
	secured.GET("/fulfillment/orders/:id/status", g.OrderStatus)
	secured.POST("/fulfillment/orders/:id/assign-driver", g.AssignDriver)
	secured.POST("/fulfillment/orders/:id/status", g.UpdateOrderStatus)
	secured.POST("/marketplace/listings", g.CreateListing)
	secured.POST("/dispatch/delivery-requests", g.RequestDelivery)

	// Merchant onboarding and multi-service capability management.
	secured.POST("/merchants", g.RegisterMerchant)
	secured.GET("/merchants/me", g.ListMyMerchants)
	secured.GET("/merchants/:id/manage", g.GetManagedMerchant)
	secured.POST("/merchants/:id/capabilities", g.EnrollMerchantCapability)
	secured.GET("/merchants/:id/capabilities", g.ListMerchantCapabilities)
	secured.POST("/merchants/:id/documents", g.AddMerchantDocument)
	secured.GET("/merchants/:id/documents", g.ListMerchantDocuments)
	secured.POST("/merchants/:id/verification/submit", g.SubmitMerchantVerification)
	// Store staff: owners invite and manage members; the invitee accepts the
	// one-time token from their own authenticated session.
	secured.POST("/merchants/:id/staff", g.InviteMerchantStaff)
	secured.GET("/merchants/:id/staff", g.ListMerchantStaff)
	secured.PUT("/merchants/:id/staff/:staffId", g.UpdateMerchantStaff)
	secured.POST("/staff/invitations/accept", g.AcceptMerchantStaffInvitation)
	// Verification and capability approval are administrative actions.

	admin := secured.Group("", auth.GinRequireRole("admin", "executive_admin"))
	admin.PUT("/merchants/:id/status", g.UpdateMerchantStatus)
	admin.PUT("/merchants/:id/capabilities/:service/status", g.UpdateMerchantCapabilityStatus)
	admin.GET("/admin/verification/queue", g.ListVerificationQueue)
	admin.GET("/admin/verification/:merchantId", g.GetVerificationReview)
	admin.POST("/admin/verification/:merchantId/documents/:documentId/review", g.ReviewMerchantDocument)
	admin.POST("/admin/cinema/movies", g.CreateCinemaMovie)
	admin.POST("/admin/cinema/cinemas", g.CreateCinemaVenue)
	admin.POST("/admin/cinema/showtimes", g.CreateCinemaShowtime)
	admin.POST("/admin/travel/trips", g.CreateTravelTrip)
	admin.POST("/admin/food/restaurants", g.CreateFoodRestaurant)
	admin.POST("/admin/food/menu-items", g.CreateFoodMenuItem)
	admin.POST("/admin/grocery/stores", g.CreateGroceryStore)
	admin.POST("/admin/grocery/products", g.CreateGroceryProduct)
	admin.GET("/admin/identity/queue", g.ListIdentityVerificationQueue)
	admin.GET("/admin/identity/verifications/:id", g.GetIdentityVerification)
	admin.GET("/admin/identity/verifications/:id/evidence/:kind", g.DownloadIdentityEvidence)
	admin.POST("/admin/identity/verifications/:id/review", g.ReviewIdentityVerification)
	admin.POST("/admin/liquor/stores", g.CreateLiquorStore)
	admin.POST("/admin/liquor/products", g.CreateLiquorProduct)
	admin.PUT("/admin/liquor/products/:id/stock", g.UpdateLiquorProductStock)

	// Estay host workspace: profile, listings, photos, amenities and calendar.
	secured.GET("/estay/host/profile", g.GetHostProfile)
	secured.PUT("/estay/host/profile", g.UpdateHostProfile)
	secured.PUT("/estay/host/merchant", g.LinkHostMerchant)
	secured.GET("/estay/host/listings", g.ListHostListings)
	secured.POST("/estay/host/listings", g.CreateStayListing)
	secured.GET("/estay/host/listings/:id", g.GetHostListing)
	secured.PUT("/estay/host/listings/:id", g.UpdateListing)
	secured.POST("/estay/host/listings/:id/status", g.SetListingStatus)
	secured.PUT("/estay/host/listings/:id/amenities", g.ReplaceListingAmenities)
	secured.POST("/estay/host/listings/:id/photos", g.AddListingPhoto)
	secured.DELETE("/estay/host/listings/:id/photos/:photoId", g.DeleteListingPhoto)
	secured.POST("/estay/host/listings/:id/cover", g.SetListingCoverPhoto)
	secured.GET("/estay/host/listings/:id/calendar", g.ListHostCalendar)
	secured.POST("/estay/host/listings/:id/blocks", g.AddCalendarBlock)
	secured.DELETE("/estay/host/listings/:id/blocks/:blockId", g.DeleteCalendarBlock)
	secured.GET("/estay/host/bookings", g.ListHostStayBookings)
	secured.POST("/estay/host/bookings/:id/confirm", g.ConfirmStayBooking)
	secured.POST("/estay/host/bookings/:id/decline", g.DeclineStayBooking)
	// Estay guest bookings.
	secured.POST("/estay/bookings", g.CreateStayBooking)
	secured.GET("/estay/bookings", g.ListMyStayBookings)
	secured.GET("/estay/bookings/:id", g.GetStayBooking)
	secured.POST("/estay/bookings/:id/pay", g.PayStayBooking)
	secured.POST("/estay/bookings/:id/cancel", g.CancelStayBooking)

	// Cinema guest seat holds, wallet payment and cancellation.
	secured.POST("/cinema/bookings", g.CreateCinemaBooking)
	secured.GET("/cinema/bookings", g.ListMyCinemaBookings)
	secured.GET("/cinema/bookings/:id", g.GetCinemaBooking)
	secured.POST("/cinema/bookings/:id/pay", g.PayCinemaBooking)
	secured.POST("/cinema/bookings/:id/cancel", g.CancelCinemaBooking)
	// Scheduled-travel booking, wallet payment and cancellation.
	secured.POST("/travel/bookings", g.CreateTravelBooking)
	secured.GET("/travel/bookings", g.ListMyTravelBookings)
	secured.GET("/travel/bookings/:id", g.GetTravelBooking)
	secured.POST("/travel/bookings/:id/pay", g.PayTravelBooking)
	secured.POST("/travel/bookings/:id/cancel", g.CancelTravelBooking)

	// Deliveries: the customer tracks a checkout group's courier tasks, and
	// either party may cancel one that has not been picked up.
	secured.GET("/dispatch/deliveries/:id", g.GetDelivery)
	secured.POST("/dispatch/deliveries/:id/cancel", g.CancelDelivery)
	// The merchant of a vendor sub-order confirms the basket is ready, then the
	// cashier verifies the courier's pickup photo and releases the order.
	secured.POST("/dispatch/deliveries/:id/ready", g.MarkDeliveryReady)
	secured.POST("/dispatch/deliveries/:id/release", g.ReleaseDelivery)
	secured.POST("/dispatch/deliveries/:id/reject-pickup", g.RejectDeliveryProof)
	// The cashier/owner queue for every business the caller manages.
	secured.GET("/dispatch/merchant/deliveries", g.ListMerchantDeliveries)
	// The customer confirms receipt after the courier's dropoff photo.
	secured.POST("/dispatch/deliveries/:id/confirm", g.ConfirmDelivery)
	secured.GET("/dispatch/orders/:id/deliveries", g.ListOrderDeliveries)

	// Rides: a rider creates, tracks and cancels their own trip.
	secured.POST("/dispatch/trips", g.CreateTrip)
	secured.GET("/dispatch/trips/:id", g.GetTrip)
	secured.POST("/dispatch/trips/:id/cancel", g.CancelTrip)
	secured.GET("/dispatch/ride-history", g.ListRideHistory)

	// Ratings: either party of a finished ride or delivery leaves a score and a
	// complaint/compliment; the summary is a person's public reputation.
	secured.POST("/dispatch/trips/:id/rating", g.RateTrip)
	secured.GET("/dispatch/trips/:id/ratings", g.ListTripRatings)
	secured.POST("/dispatch/deliveries/:id/rating", g.RateDelivery)
	secured.GET("/dispatch/deliveries/:id/ratings", g.ListDeliveryRatings)
	secured.GET("/dispatch/ratings/summary", g.GetRatingSummary)

	// Realtime streams. EventSource cannot send an Authorization header, so
	// these routes also accept ?token=; every other route keeps header/cookie
	// auth only. The trip stream is authorized by GetTrip before subscribing.
	streams := api.Group("", validator.GinMiddleware(auth.GinConfig{AllowQuery: true}))
	streams.GET("/dispatch/trips/:id/locations", g.StreamTripLocations)
	streamsDriver := streams.Group("", auth.GinRequireRole("driver"))
	streamsDriver.GET("/dispatch/driver/stream", g.StreamDriverEvents)

	// Driver-only: dispatch mutations.
	driver := secured.Group("", auth.GinRequireRole("driver"))
	driver.PUT("/dispatch/driver/location", g.UpdateDriverLocation)
	driver.PUT("/dispatch/driver/status", g.SetDriverAvailability)
	driver.GET("/dispatch/driver/tasks", g.ListDriverTasks)

	// Driver-only: the ride offer feed and the accepted-ride transitions.
	driver.GET("/dispatch/ride-requests", g.ListRideRequests)
	driver.POST("/dispatch/trips/:id/accept", g.AcceptTrip)
	driver.POST("/dispatch/trips/:id/decline", g.DeclineTrip)
	driver.POST("/dispatch/trips/:id/start", g.StartTrip)
	driver.POST("/dispatch/trips/:id/complete", g.CompleteTrip)

	// Driver-only: the courier offer feed, the delivery transitions, and the
	// courier's finished-work history.
	driver.GET("/dispatch/delivery-requests", g.ListDeliveryRequests)
	driver.GET("/dispatch/delivery-history", g.ListDeliveryHistory)
	driver.POST("/dispatch/deliveries/:id/accept", g.AcceptDelivery)
	driver.POST("/dispatch/deliveries/:id/decline", g.DeclineDelivery)
	driver.POST("/dispatch/deliveries/:id/pickup", g.PickUpDelivery)
	driver.POST("/dispatch/deliveries/:id/complete", g.CompleteDelivery)
}
