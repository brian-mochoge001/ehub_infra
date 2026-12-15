package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"ehub/clients"
	cinemapb "ehub/proto/cinema"

	"google.golang.org/grpc"
)

type fakeCinemaClient struct {
	cinemapb.CinemaServiceClient
	movies    *cinemapb.ListMoviesResponse
	booking   *cinemapb.Booking
	createReq *cinemapb.CreateBookingRequest
}

func (f *fakeCinemaClient) ListMovies(context.Context, *cinemapb.ListMoviesRequest, ...grpc.CallOption) (*cinemapb.ListMoviesResponse, error) {
	return f.movies, nil
}

func (f *fakeCinemaClient) CreateBooking(_ context.Context, req *cinemapb.CreateBookingRequest, _ ...grpc.CallOption) (*cinemapb.CreateBookingResponse, error) {
	f.createReq = req
	return &cinemapb.CreateBookingResponse{Booking: f.booking}, nil
}

func (f *fakeCinemaClient) CreateMovie(context.Context, *cinemapb.CreateMovieRequest, ...grpc.CallOption) (*cinemapb.CreateMovieResponse, error) {
	return &cinemapb.CreateMovieResponse{Movie: &cinemapb.Movie{Id: "movie-1", Title: "Created"}}, nil
}

func TestCinemaPublicCatalogueUsesProtoFieldNames(t *testing.T) {
	gateway := New(&clients.Clients{
		Cinema: &fakeCinemaClient{
			movies: &cinemapb.ListMoviesResponse{
				Movies: []*cinemapb.Movie{{Id: "movie-1", Title: "A Film", Status: "now_playing"}},
			},
		},
	})
	engine, _ := newTestRouter(t, gateway)

	recorder := do(engine, http.MethodGet, "/api/v1/gateway/cinema/movies", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	movies, ok := body["movies"].([]any)
	if !ok || len(movies) != 1 {
		t.Fatalf("movies = %#v", body["movies"])
	}
	first := movies[0].(map[string]any)
	if first["title"] != "A Film" || first["status"] != "now_playing" {
		t.Fatalf("movie = %#v", first)
	}
}

func TestCinemaBookingForwardsSeatsForSignedInUser(t *testing.T) {
	fake := &fakeCinemaClient{
		booking: &cinemapb.Booking{
			Id: "booking-1", ShowtimeId: "showtime-1", Status: "pending",
		},
	}
	gateway := New(&clients.Clients{Cinema: fake})
	engine, validator := newTestRouter(t, gateway)

	token, err := validator.Generate("user-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := doJSON(engine, http.MethodPost, "/api/v1/gateway/cinema/bookings", token,
		`{"showtime_id":"showtime-1","seat_codes":["A1","A2"],"guest_note":"window"}`)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", recorder.Code, recorder.Body.String())
	}
	if fake.createReq.GetShowtimeId() != "showtime-1" {
		t.Fatalf("showtime_id = %q", fake.createReq.GetShowtimeId())
	}
	if len(fake.createReq.GetSeatCodes()) != 2 || fake.createReq.GetSeatCodes()[1] != "A2" {
		t.Fatalf("seat_codes = %v", fake.createReq.GetSeatCodes())
	}
}

func TestCinemaAdminCatalogueRequiresAdminRole(t *testing.T) {
	gateway := New(&clients.Clients{Cinema: &fakeCinemaClient{}})
	engine, validator := newTestRouter(t, gateway)

	userToken, err := validator.Generate("user-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	adminToken, err := validator.Generate("admin-1", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"title":"A Film","duration_minutes":120}`

	if recorder := doJSON(engine, http.MethodPost, "/api/v1/gateway/admin/cinema/movies", userToken, body); recorder.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403", recorder.Code)
	}
	if recorder := doJSON(engine, http.MethodPost, "/api/v1/gateway/admin/cinema/movies", adminToken, body); recorder.Code != http.StatusCreated {
		t.Fatalf("admin status = %d, want 201: %s", recorder.Code, recorder.Body.String())
	}
}
