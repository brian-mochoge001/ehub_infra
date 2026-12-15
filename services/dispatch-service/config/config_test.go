package config

import (
	"testing"
	"time"
)

func TestLoadSelectsPhotonWhenURLIsConfigured(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("PLACES_PROVIDER", "")
	t.Setenv("PHOTON_URL", "http://photon:2322")
	t.Setenv("OSRM_URL", "http://osrm:5000")
	t.Setenv("OSRM_TIMEOUT_SECONDS", "7")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PlacesProvider != "photon" {
		t.Fatalf("provider = %q, want photon", cfg.PlacesProvider)
	}
	if cfg.PhotonURL != "http://photon:2322" {
		t.Fatalf("photon url = %q", cfg.PhotonURL)
	}
	if cfg.OSRMURL != "http://osrm:5000" {
		t.Fatalf("osrm url = %q", cfg.OSRMURL)
	}
	if cfg.OSRMTimeout != 7*time.Second {
		t.Fatalf("osrm timeout = %s, want 7s", cfg.OSRMTimeout)
	}
}

func TestLoadDefaultsToGoogleWithoutPhotonURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("PLACES_PROVIDER", "")
	t.Setenv("PHOTON_URL", "")
	t.Setenv("PHOTON_BASE_URL", "")
	t.Setenv("OSRM_URL", "")
	t.Setenv("OSRM_BASE_URL", "")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PlacesProvider != "google" {
		t.Fatalf("provider = %q, want google", cfg.PlacesProvider)
	}
	if cfg.OSRMURL != "" {
		t.Fatalf("osrm url = %q, want empty fallback", cfg.OSRMURL)
	}
}

func TestLoadDefaultsPhotonURLForExplicitPhotonProvider(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("PLACES_PROVIDER", "photon")
	t.Setenv("PHOTON_URL", "")
	t.Setenv("PHOTON_BASE_URL", "")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PhotonURL != "http://localhost:2322" {
		t.Fatalf("photon url = %q", cfg.PhotonURL)
	}
}

func TestLoadRejectsUnknownPlacesProvider(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("PLACES_PROVIDER", "nominatim")

	if _, err := Load(); err == nil {
		t.Fatal("expected an error for an unknown places provider")
	}
}
