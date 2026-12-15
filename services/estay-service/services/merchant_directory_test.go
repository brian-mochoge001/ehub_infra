package services

import (
	"context"
	"errors"
	"testing"
	"time"

	merchantpb "ehub/proto/merchant"

	"google.golang.org/grpc"
)

// fakeMerchantClient embeds the generated client interface so only the two
// registry reads used by the approval gate need implementations.
type fakeMerchantClient struct {
	merchantpb.MerchantServiceClient
	merchants     []*merchantpb.Merchant
	merchantErr   error
	capabilities  []*merchantpb.Capability
	capabilityErr error
}

func (f *fakeMerchantClient) ListMyMerchants(context.Context, *merchantpb.ListMyMerchantsRequest, ...grpc.CallOption) (*merchantpb.ListMyMerchantsResponse, error) {
	if f.merchantErr != nil {
		return nil, f.merchantErr
	}
	return &merchantpb.ListMyMerchantsResponse{Merchants: f.merchants}, nil
}

func (f *fakeMerchantClient) ListCapabilities(context.Context, *merchantpb.ListCapabilitiesRequest, ...grpc.CallOption) (*merchantpb.ListCapabilitiesResponse, error) {
	if f.capabilityErr != nil {
		return nil, f.capabilityErr
	}
	return &merchantpb.ListCapabilitiesResponse{Capabilities: f.capabilities}, nil
}

func directoryFor(client *fakeMerchantClient) *merchantGRPCDirectory {
	return &merchantGRPCDirectory{client: client, timeout: time.Second}
}

func approvedMerchant() *merchantpb.Merchant {
	return &merchantpb.Merchant{
		Id:                 "merchant-1",
		Name:               "Test Stay Vendor",
		VerificationStatus: "approved",
		IsActive:           true,
	}
}

func TestMerchantDirectoryOwnedMerchant(t *testing.T) {
	client := &fakeMerchantClient{merchants: []*merchantpb.Merchant{approvedMerchant()}}
	directory := directoryFor(client)

	access, err := directory.OwnedMerchant(context.Background(), "session", "merchant-1")
	if err != nil {
		t.Fatalf("OwnedMerchant: %v", err)
	}
	if access.MerchantID != "merchant-1" || access.VerificationStatus != "approved" {
		t.Fatalf("access = %#v", access)
	}
}

func TestMerchantDirectoryRejectsUnownedMerchant(t *testing.T) {
	client := &fakeMerchantClient{merchants: []*merchantpb.Merchant{approvedMerchant()}}
	directory := directoryFor(client)

	_, err := directory.OwnedMerchant(context.Background(), "session", "merchant-2")
	if !errors.Is(err, ErrNotApproved) {
		t.Fatalf("err = %v, want ErrNotApproved", err)
	}
}

func TestMerchantDirectoryRequiresSession(t *testing.T) {
	directory := directoryFor(&fakeMerchantClient{})

	_, err := directory.OwnedMerchant(context.Background(), "  ", "merchant-1")
	if !errors.Is(err, ErrNotApproved) {
		t.Fatalf("err = %v, want ErrNotApproved", err)
	}
}

func TestPublishAccessRequiresActiveCapability(t *testing.T) {
	cases := []struct {
		name         string
		merchant     *merchantpb.Merchant
		capabilities []*merchantpb.Capability
		wantErr      bool
	}{
		{
			name:         "approved and active",
			merchant:     approvedMerchant(),
			capabilities: []*merchantpb.Capability{{ServiceType: "estay", Status: "active"}},
		},
		{
			name:         "pending verification",
			merchant:     &merchantpb.Merchant{Id: "merchant-1", VerificationStatus: "pending", IsActive: true},
			capabilities: []*merchantpb.Capability{{ServiceType: "estay", Status: "active"}},
			wantErr:      true,
		},
		{
			name:         "inactive store",
			merchant:     &merchantpb.Merchant{Id: "merchant-1", VerificationStatus: "approved", IsActive: false},
			capabilities: []*merchantpb.Capability{{ServiceType: "estay", Status: "active"}},
			wantErr:      true,
		},
		{
			name:         "pending capability",
			merchant:     approvedMerchant(),
			capabilities: []*merchantpb.Capability{{ServiceType: "estay", Status: "pending"}},
			wantErr:      true,
		},
		{
			name:         "suspended capability",
			merchant:     approvedMerchant(),
			capabilities: []*merchantpb.Capability{{ServiceType: "estay", Status: "suspended"}},
			wantErr:      true,
		},
		{
			name:         "not enrolled in estay",
			merchant:     approvedMerchant(),
			capabilities: []*merchantpb.Capability{{ServiceType: "efood", Status: "active"}},
			wantErr:      true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			directory := directoryFor(&fakeMerchantClient{
				merchants:    []*merchantpb.Merchant{tc.merchant},
				capabilities: tc.capabilities,
			})
			_, err := directory.PublishAccess(context.Background(), "session", "merchant-1")
			if tc.wantErr {
				if !errors.Is(err, ErrNotApproved) {
					t.Fatalf("err = %v, want ErrNotApproved", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("PublishAccess: %v", err)
			}
		})
	}
}
