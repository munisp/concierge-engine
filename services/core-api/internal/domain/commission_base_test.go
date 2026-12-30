package domain

// DDPortugal §6: partner commission on the booking total with VAT (default) or without it, as a setting.

import (
	"context"
	"fmt"
	"testing"

	"concierge-engine/services/core-api/internal/model"
)

func TestCommissionBaseGrossOrNet(t *testing.T) {
	for _, base := range []string{"", "gross", "net"} {
		t.Run("base="+base, func(t *testing.T) {
			s := testServices(t, Deps{})
			ctx := context.Background()
			tenantID := seedTenant(t, s)
			seedCatalog63(t, s, tenantID)
			setTenantTax(t, s, tenantID, model.TaxConfig{Engine: "flat", Country: "PT", VATRateBP: 600, PricesIncludeTax: true})
			ten, _ := s.Store.Tenants().Get(ctx, tenantID)
			ten.PricingRules.CommissionBase = base
			if _, err := s.Tenants.UpdateConfig(ctx, ten); err != nil {
				t.Fatal(err)
			}
			agency := seedPartner56(t, s, tenantID, "Agency "+base, 10)
			if _, err := s.Channels.SetPartnerKind(ctx, tenantID, agency.ID, model.PartnerKindTravelAgency); err != nil {
				t.Fatal(err)
			}
			r, err := s.Channels.CreateSourcedRequest(ctx, tenantID, agency.ID, &SourcedRequestInput{GuestName: "Base Guest", GuestPhone: "+351910000001",
				Items: []model.ServiceItem{sourceItem63(s)}, IdempotencyKey: "base-" + base})
			if err != nil {
				t.Fatal(err)
			}
			q, _, err := s.Booking.QuoteRequest(ctx, tenantID, r.ID)
			if err != nil {
				t.Fatal(err)
			}
			if q.TaxMinor <= 0 {
				t.Fatalf("quote has no VAT: %+v", q)
			}
			if _, err := s.Booking.Confirm(ctx, tenantID, q.ID); err != nil {
				t.Fatal(err)
			}
			want := (q.TotalMinor*10 + 50) / 100
			if base == "net" {
				want = ((q.TotalMinor-q.TaxMinor)*10 + 50) / 100
			}
			po := commissionPayouts56(t, s, tenantID, agency.ID)
			if len(po) != 1 || po[0].AmountMinor != want {
				t.Fatalf("commission on %q base: got %+v, want %d (total %d, VAT %d)", base, po, want, q.TotalMinor, q.TaxMinor)
			}
		})
	}
	s := testServices(t, Deps{})
	ten, _ := s.Store.Tenants().Get(context.Background(), seedTenant(t, s))
	ten.PricingRules.CommissionBase = "half"
	if _, err := s.Tenants.UpdateConfig(context.Background(), ten); err == nil {
		t.Fatal(fmt.Sprint("unknown commission base accepted"))
	}
}
