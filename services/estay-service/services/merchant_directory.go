package services

import (
	"context"
	"fmt"
	"strings"
	"time"

	merchantpb "ehub/proto/merchant"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

// MerchantAccess is the subset of the vendor registry that Estay needs to make
// an onboarding decision. It deliberately does not carry contact details.
type MerchantAccess struct {
	MerchantID         string
	Name               string
	VerificationStatus string
	IsActive           bool
	CapabilityStatus   string
}

// MerchantDirectory is the Estay service's read-only view of the merchant
// registry. The session token is forwarded so the merchant service can prove
// that the caller owns the store it is linking.
type MerchantDirectory interface {
	OwnedMerchant(ctx context.Context, token, merchantID string) (MerchantAccess, error)
	PublishAccess(ctx context.Context, token, merchantID string) (MerchantAccess, error)
}

type merchantGRPCDirectory struct {
	client  merchantpb.MerchantServiceClient
	timeout time.Duration
}

// NewMerchantDirectory connects to the merchant registry. An empty address
// returns nil; the service then fails closed when a host tries to link or
// publish, rather than silently skipping the approval gate.
func NewMerchantDirectory(addr string, timeout time.Duration) (MerchantDirectory, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil, nil
	}
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("connect merchant registry: %w", err)
	}
	return &merchantGRPCDirectory{
		client:  merchantpb.NewMerchantServiceClient(conn),
		timeout: timeout,
	}, nil
}

func (d *merchantGRPCDirectory) callContext(ctx context.Context, token string) (context.Context, context.CancelFunc) {
	callCtx, cancel := context.WithTimeout(ctx, d.timeout)
	if token != "" {
		callCtx = metadata.AppendToOutgoingContext(callCtx, "authorization", "Bearer "+token)
	}
	return callCtx, cancel
}

func (d *merchantGRPCDirectory) OwnedMerchant(ctx context.Context, token, merchantID string) (MerchantAccess, error) {
	if strings.TrimSpace(token) == "" {
		return MerchantAccess{}, fmt.Errorf("%w: a valid session is required to link a vendor store", ErrNotApproved)
	}
	callCtx, cancel := d.callContext(ctx, token)
	defer cancel()

	resp, err := d.client.ListMyMerchants(callCtx, &merchantpb.ListMyMerchantsRequest{})
	if err != nil {
		return MerchantAccess{}, fmt.Errorf("verify merchant ownership: %w", err)
	}
	for _, merchant := range resp.GetMerchants() {
		if merchant.GetId() != merchantID {
			continue
		}
		return MerchantAccess{
			MerchantID:         merchant.GetId(),
			Name:               merchant.GetName(),
			VerificationStatus: merchant.GetVerificationStatus(),
			IsActive:           merchant.GetIsActive(),
		}, nil
	}
	return MerchantAccess{}, fmt.Errorf("%w: merchant store is not available to this account", ErrNotApproved)
}

func (d *merchantGRPCDirectory) PublishAccess(ctx context.Context, token, merchantID string) (MerchantAccess, error) {
	access, err := d.OwnedMerchant(ctx, token, merchantID)
	if err != nil {
		return MerchantAccess{}, err
	}
	if !access.IsActive {
		return access, fmt.Errorf("%w: merchant store is inactive", ErrNotApproved)
	}
	if access.VerificationStatus != "approved" {
		return access, fmt.Errorf("%w: merchant verification is %s", ErrNotApproved, access.VerificationStatus)
	}

	callCtx, cancel := d.callContext(ctx, token)
	defer cancel()
	resp, err := d.client.ListCapabilities(callCtx, &merchantpb.ListCapabilitiesRequest{MerchantId: merchantID})
	if err != nil {
		return access, fmt.Errorf("verify eStay capability: %w", err)
	}
	for _, capability := range resp.GetCapabilities() {
		if capability.GetServiceType() != "estay" {
			continue
		}
		access.CapabilityStatus = capability.GetStatus()
		if capability.GetStatus() != "active" {
			return access, fmt.Errorf("%w: eStay capability is %s", ErrNotApproved, capability.GetStatus())
		}
		return access, nil
	}
	return access, fmt.Errorf("%w: merchant store is not enrolled in eStay", ErrNotApproved)
}
