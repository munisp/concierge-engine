package domain

import (
	"context"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

type TenantService struct{ s *Services }

func (svc *TenantService) Create(ctx context.Context, t *model.Tenant) (*model.Tenant, error) {
	if t.Slug == "" || t.Name == "" {
		return nil, httpx.ErrValidation
	}
	t.Slug = strings.ToLower(t.Slug)
	if t.ID == "" {
		t.ID = NewID()
	}
	if t.Archetype == "" {
		t.Archetype = "new_entrant"
	}
	if t.PricingRules.Currency == "" {
		t.PricingRules.Currency = "EUR"
		t.PricingRules.DepositPct = 0.30
		t.PricingRules.QuoteTTLSeconds = 3600
		t.PricingRules.PlatformFeePct = 0.03
	}
	if t.SLAConfig.QuoteSLASeconds == 0 {
		t.SLAConfig.QuoteSLASeconds = 3600 // Taylor's 1-hour promise
	}
	if t.Tier2LimitMinor == 0 {
		t.Tier2LimitMinor = defaultTier2LimitMinor(t.PricingRules.Currency)
	}
	// Phase 3: regional residency (Master Spec §13). EU is the default home;
	// UAE is the only other residency region currently offered.
	if t.Region == "" {
		t.Region = "EU"
	}
	if t.Region != "EU" && t.Region != "UAE" {
		return nil, httpx.ErrValidation
	}
	if t.ReferralFeePct == 0 {
		t.ReferralFeePct = 0.10 // network default; 0 means "unset", not "free"
	}
	// 2026-12-16: a new business works in its currency's zone unless it says otherwise.
	if t.TimeZone == "" {
		t.TimeZone = CurrencyZones[strings.ToUpper(t.PricingRules.Currency)]
	}
	if !ValidTimeZone(t.TimeZone) {
		return nil, httpx.ErrValidation
	}
	// Identity-check limits default to euro amounts (Phase 47); a naira business would otherwise need a
	// check on every ride. Give it the same naira limits the demo businesses use.
	if t.KycConfig.StandardAboveMinor == 0 && t.KycConfig.EnhancedAboveMinor == 0 {
		if d, ok := kycCurrencyDefaults[strings.ToUpper(t.PricingRules.Currency)]; ok {
			t.KycConfig.StandardAboveMinor, t.KycConfig.EnhancedAboveMinor = d[0], d[1]
		}
	}
	t.CreatedAt = svc.s.Now()
	if err := svc.s.Store.Tenants().Create(ctx, t); err != nil {
		return nil, err
	}
	svc.s.Events.Emit(ctx, t.ID, "tenant", t.ID, "tenant.created", map[string]any{"slug": t.Slug})
	return t, nil
}

func (svc *TenantService) Get(ctx context.Context, id string) (*model.Tenant, error) {
	return svc.s.Store.Tenants().Get(ctx, id)
}

func (svc *TenantService) List(ctx context.Context) ([]model.Tenant, error) {
	return svc.s.Store.Tenants().List(ctx)
}

func (svc *TenantService) UpdateConfig(ctx context.Context, t *model.Tenant) (*model.Tenant, error) {
	if !ValidTimeZone(t.TimeZone) {
		return nil, httpx.ErrValidation
	}
	if b := t.PricingRules.CommissionBase; b != "" && b != "gross" && b != "net" {
		return nil, httpx.ErrValidation // DDPortugal §6
	}
	if c := t.PricingRules.Cancellation; c != nil && (c.FreeHours < 0 || c.FreeHours > 24*30 ||
		c.LateFeePct < 0 || c.LateFeePct > 100 || c.NoShowFeePct < 0 || c.NoShowFeePct > 100) {
		return nil, httpx.ErrValidation // DDPortugal BKG-08
	}
	if c := t.PricingRules.Cancellation; c != nil {
		if len(c.Tiers) > 10 {
			return nil, httpx.ErrValidation
		}
		for _, tr := range c.Tiers {
			if tr.WithinHours < 1 || tr.WithinHours > 24*90 || tr.FeePct < 0 || tr.FeePct > 100 {
				return nil, httpx.ErrValidation
			}
		}
	}
	if h := t.DispatchConfig.TrackingLinkHours; h < 0 || h > 24*90 {
		return nil, httpx.ErrValidation // DDPortugal TRK-04
	}
	if m := t.DispatchConfig.AckWithinMinutes; m < 0 || m > 24*60 {
		return nil, httpx.ErrValidation // DDPortugal DSP-07
	}
	if m := t.DispatchConfig.DuplicateWindowMinutes; m < 0 || m > 7*24*60 {
		return nil, httpx.ErrValidation // DDPortugal CHN-04
	}
	if err := svc.s.Store.Tenants().UpdateConfig(ctx, t); err != nil {
		return nil, err
	}
	svc.s.Events.Emit(ctx, t.ID, "tenant", t.ID, "tenant.config_updated", nil)
	return t, nil
}

// SetAutonomyDial changes the AI autonomy dial (0..3). Raised only on eval
// evidence (AI spec §7) — enforced here by requiring an evidence reference.
func (svc *TenantService) SetAutonomyDial(ctx context.Context, tenantID string, dial int, evidenceRef string) error {
	if dial < 0 || dial > 3 {
		return httpx.ErrValidation
	}
	if dial > 0 && evidenceRef == "" {
		return httpx.ErrValidation // autonomy dial rises only on eval evidence
	}
	t, err := svc.s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return err
	}
	t.AutonomyDial = dial
	if err := svc.s.Store.Tenants().UpdateConfig(ctx, t); err != nil {
		return err
	}
	svc.s.Events.Emit(ctx, tenantID, "tenant", tenantID, "tenant.autonomy_changed",
		map[string]any{"dial": dial, "evidence": evidenceRef})
	return nil
}

// defaultTier2LimitMinor is the auto-approve ceiling for a new tenant, in its
// own currency. 50000 minor units is EUR 500 but only NGN 500, which sent
// every naira quote to the human queue.
func defaultTier2LimitMinor(currency string) int64 {
	if currency == "NGN" {
		return 75_000_000 // NGN 750,000
	}
	return 50_000
}

// CurrencyZones: the zone a business works in when it has not set one, from its currency.
var CurrencyZones = map[string]string{
	"NGN": "Africa/Lagos", "EUR": "Europe/Lisbon", "GBP": "Europe/London", "AED": "Asia/Dubai",
	"GHS": "Africa/Accra", "KES": "Africa/Nairobi", "ZAR": "Africa/Johannesburg", "USD": "America/New_York",
}

// kycCurrencyDefaults: {standard, enhanced} identity-check limits in minor units for currencies where the
// euro defaults make no sense. NGN: ₦15m / ₦150m.
var kycCurrencyDefaults = map[string][2]int64{
	"NGN": {1_500_000_000, 15_000_000_000},
}

// ValidTimeZone: "" (not set) or an IANA zone name this server knows.
func ValidTimeZone(name string) bool {
	if name == "" {
		return true
	}
	if name == "Local" || len(name) > 64 {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}

// TenantZone is the zone a business's times are shown and read in: its own setting, else the zone of
// currency (its catalog's, or its pricing currency), else UTC.
func TenantZone(t *model.Tenant, currency string) *time.Location {
	names := []string{}
	if t != nil {
		names = append(names, t.TimeZone)
	}
	names = append(names, CurrencyZones[strings.ToUpper(currency)])
	if t != nil {
		names = append(names, CurrencyZones[strings.ToUpper(t.PricingRules.Currency)])
	}
	for _, n := range names {
		if n == "" {
			continue
		}
		if loc, err := time.LoadLocation(n); err == nil {
			return loc
		}
	}
	return time.UTC
}

// ZoneName is the IANA name of the business's zone (see TenantZone), for views that show times.
func (s *Services) ZoneName(ctx context.Context, tenantID string) string {
	t, err := s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return "UTC"
	}
	return TenantZone(t, "").String()
}
