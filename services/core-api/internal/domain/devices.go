package domain

import (
	"context"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// DeviceService manages the tenant-scoped push token registry.
type DeviceService struct {
	s *Services
}

func NewDeviceService(s *Services) *DeviceService {
	return &DeviceService{s: s}
}

// RegisterToken upserts a device token for a client.
func (svc *DeviceService) RegisterToken(ctx context.Context, tenantID, clientID, token, platform string) (*model.DeviceToken, error) {
	if tenantID == "" || clientID == "" || token == "" {
		return nil, httpx.ErrValidation
	}
	if platform == "" {
		platform = "ios"
	}
	d := &model.DeviceToken{
		ID:       NewID(),
		TenantID: tenantID,
		ClientID: clientID,
		Token:    token,
		Platform: platform,
	}
	if err := svc.s.Store.Devices().UpsertToken(ctx, d); err != nil {
		return nil, err
	}
	return d, nil
}

// TokensForClient returns the client's registered device tokens.
func (svc *DeviceService) TokensForClient(ctx context.Context, tenantID, clientID string) ([]model.DeviceToken, error) {
	return svc.s.Store.Devices().TokensForClient(ctx, tenantID, clientID)
}

// DeleteToken removes a device token.
func (svc *DeviceService) DeleteToken(ctx context.Context, tenantID, id string) error {
	return svc.s.Store.Devices().DeleteToken(ctx, tenantID, id)
}
