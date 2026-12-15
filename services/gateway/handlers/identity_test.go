package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"ehub/clients"
	identitypb "ehub/proto/identity"

	"google.golang.org/grpc"
)

type fakeIdentityGatewayClient struct {
	identitypb.IdentityServiceClient
	eligibility *identitypb.CheckLiquorEligibilityResponse
	called      bool
}

func (f *fakeIdentityGatewayClient) CheckLiquorEligibility(context.Context, *identitypb.CheckLiquorEligibilityRequest, ...grpc.CallOption) (*identitypb.CheckLiquorEligibilityResponse, error) {
	f.called = true
	return f.eligibility, nil
}

func TestIdentityEligibilityRequiresSessionAndUsesProtoFieldNames(t *testing.T) {
	fake := &fakeIdentityGatewayClient{
		eligibility: &identitypb.CheckLiquorEligibilityResponse{
			Eligible:         true,
			Status:           "approved",
			Reason:           "verified adult national ID",
			VerificationId:   "verification-1",
			VerifiedFullName: "Jane Doe",
		},
	}
	gateway := New(&clients.Clients{Identity: fake})
	engine, validator := newTestRouter(t, gateway)

	if recorder := do(engine, http.MethodGet, "/api/v1/gateway/identity/eligibility", ""); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", recorder.Code)
	}
	if fake.called {
		t.Fatal("identity eligibility was called without a session")
	}

	token, err := validator.Generate("user-1", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	recorder := do(engine, http.MethodGet, "/api/v1/gateway/identity/eligibility", token)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["eligible"] != true || body["status"] != "approved" || body["verification_id"] != "verification-1" || body["verified_full_name"] != "Jane Doe" {
		t.Fatalf("eligibility = %#v", body)
	}
	if !fake.called {
		t.Fatal("identity eligibility was not forwarded")
	}
}
