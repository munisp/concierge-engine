package partnerbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// FleetRequest asks LiveryOS to set up a Concierge business's own fleet (2026-12-30).
type FleetRequest struct {
	FleetID      string `json:"fleet_id"`
	Name         string `json:"name"`
	Market       string `json:"market"`
	CEBusinessID string `json:"ce_business_id"`
}

// FleetGrant is LiveryOS's answer: the fleet and its own partner key (shown once).
type FleetGrant struct {
	FleetID string `json:"fleet_id"`
	Market  string `json:"market"`
	Created bool   `json:"created"`
	KeyID   string `json:"key_id"`
	APIKey  string `json:"api_key"`
}

// Provisioner calls LiveryOS's POST /api/platform/fleets with the shared provisioning secret.
type Provisioner struct {
	baseURL, secret string
	http            HTTPClient
}

func NewProvisioner(baseURL, secret string, hc HTTPClient) (*Provisioner, error) {
	if !strings.HasPrefix(baseURL, "https://") {
		return nil, fmt.Errorf("%w: base URL must be https, got %q", ErrNotConfigured, baseURL)
	}
	if secret == "" {
		return nil, fmt.Errorf("%w: provisioning secret required", ErrNotConfigured)
	}
	if hc == nil {
		hc = http.DefaultClient
	}
	return &Provisioner{baseURL: strings.TrimRight(baseURL, "/"), secret: secret, http: hc}, nil
}

func (p *Provisioner) Provision(ctx context.Context, in FleetRequest) (*FleetGrant, error) {
	body, _ := json.Marshal(in)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/api/platform/fleets", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Provision-Key", p.secret)
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("LiveryOS could not be reached: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error.Message == "" {
			e.Error.Message = truncate(string(data), 200)
		}
		return nil, fmt.Errorf("LiveryOS refused (%d %s): %s", resp.StatusCode, e.Error.Code, e.Error.Message)
	}
	var g FleetGrant
	if err := json.Unmarshal(data, &g); err != nil || g.APIKey == "" || g.FleetID == "" {
		return nil, fmt.Errorf("LiveryOS answer was not a fleet grant")
	}
	return &g, nil
}
