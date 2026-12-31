package domain

// DDPortugal BKG-05 (2026-12-30): try a price before publishing a rule. The same steps as a real quote
// (catalogue service, distance or hours, the partner's rate card, tax), with nothing saved.

import (
	"context"
	"math"
	"strings"

	"concierge-engine/services/core-api/internal/model"
)

type PriceTryInput struct {
	CatalogServiceID string  `json:"catalog_service_id"`
	Vertical         string  `json:"vertical"`
	VehicleClass     string  `json:"vehicle_class"`
	PartnerID        string  `json:"partner_id"` // empty = a direct client
	PickupAt         int64   `json:"pickup_at"`
	Pickup           string  `json:"pickup"`
	Dropoff          string  `json:"dropoff"`
	KM               float64 `json:"km"` // road distance; 0 = worked out from the addresses
	Hours            int     `json:"hours"`
	Passengers       int     `json:"passengers"`
}

type PriceTryResult struct {
	Service    string            `json:"service,omitempty"`
	KM         float64           `json:"km,omitempty"`
	Lines      []model.QuoteLine `json:"lines"`
	TotalMinor int64             `json:"total_minor"`
	TaxMinor   int64             `json:"tax_minor"`
	Deposit    int64             `json:"deposit_minor"`
	Currency   string            `json:"currency"`
	Instant    bool              `json:"instant"`  // a real booking would be priced on its own
	Notes      []string          `json:"notes"`    // why not, and what applied
}

func (svc *BookingService) TryPrice(ctx context.Context, tenantID string, in PriceTryInput) (*PriceTryResult, error) {
	tenant, err := svc.s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	catalog, err := svc.s.Store.Catalog().List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if in.Passengers <= 0 {
		in.Passengers = 1
	}
	if in.PickupAt <= 0 {
		in.PickupAt = svc.s.Now().Add(48 * 3600e9).Unix()
	}
	item := model.ServiceItem{ID: "try", Vertical: strings.TrimSpace(in.Vertical), VehicleClass: strings.TrimSpace(in.VehicleClass),
		PickupAt: in.PickupAt, Passengers: in.Passengers, Hours: in.Hours, PickupAddress: in.Pickup, DropoffAddress: in.Dropoff,
		Attributes: map[string]string{}}
	res := &PriceTryResult{Lines: []model.QuoteLine{}, Notes: []string{}}
	if in.CatalogServiceID != "" {
		item.Attributes["catalog_service_id"] = in.CatalogServiceID
		for _, c := range catalog {
			if c.ID == in.CatalogServiceID && item.Vertical == "" {
				item.Vertical = c.Vertical
			}
		}
	}
	if in.KM > 0 {
		// The quote engine prices road km = straight line × 1.3 × the business's adjustment; place the ends so
		// that works out to exactly the distance asked for.
		adj := 1 + tenant.PricingRules.PerKMAdjustmentPct
		item.PickupLat, item.PickupLng = 38.7, -9.1
		item.DropoffLat, item.DropoffLng = 38.7+in.KM/1.3/adj/111.19492664455873, -9.1
	} else if in.Pickup != "" && in.Dropoff != "" && svc.s.Geo != nil {
		a, err1 := svc.s.Geo.Geocode(ctx, in.Pickup)
		b, err2 := svc.s.Geo.Geocode(ctx, in.Dropoff)
		if err1 == nil && err2 == nil {
			item.PickupLat, item.PickupLng, item.DropoffLat, item.DropoffLng = a.Lat, a.Lng, b.Lat, b.Lng
		} else {
			res.Notes = append(res.Notes, "An address was not found, so no distance was priced; enter the km instead.")
		}
	}
	if item.DropoffLat != 0 {
		res.KM = math.Round(EstimateKM(item.PickupLat, item.PickupLng, item.DropoffLat, item.DropoffLng, tenant.PricingRules)*10) / 10
	}
	cat := matchCatalog(catalog, item)
	if cat == nil {
		res.Notes = append(res.Notes, "No active catalogue service matches this trip, so a real booking would wait for a person to price it.")
		res.Currency = tenant.PricingRules.Currency
		return res, nil
	}
	res.Service = cat.Name
	if !cat.AutoQuotable {
		res.Notes = append(res.Notes, "This service is not priced automatically, so a real booking would wait for a person to price it.")
	}
	cp := *cat
	cp.AutoQuotable = true
	r := &model.ServiceRequest{TenantID: tenantID, Items: []model.ServiceItem{item}, SourceKind: model.SourceDirect}
	lines, total, deposit, currency, _ := BuildQuote(*tenant, []model.CatalogService{cp}, r, svc.s.Now())
	if in.PartnerID != "" {
		p, err := svc.s.Store.Partners().Get(ctx, tenantID, in.PartnerID)
		if err != nil {
			return nil, err
		}
		r.SourcePartnerID, r.SourceKind = p.ID, p.Kind
		if r.SourceKind == "" {
			r.SourceKind = model.PartnerKindTourOperator
		}
		if adjLines, delta := svc.s.RateCards.applyToQuote(ctx, tenantID, r, lines, currency); delta != 0 {
			lines = append(lines, adjLines...)
			total += delta
			res.Notes = append(res.Notes, p.Name+"'s rate card applied.")
		} else {
			res.Notes = append(res.Notes, p.Name+" has no rate card that applies to this trip; the standard price is used.")
		}
		if tenant.PricingRules.DepositPct > 0 {
			deposit = int64(math.Round(float64(total) * tenant.PricingRules.DepositPct))
		}
	}
	taxLine, taxMinor, _ := svc.applyTax(ctx, tenant, total, currency, "")
	if taxLine != nil {
		lines = append(lines, *taxLine)
		if !taxIncluded(tenant) {
			total += taxMinor
		}
		if tenant.PricingRules.DepositPct > 0 {
			deposit = int64(math.Round(float64(total) * tenant.PricingRules.DepositPct))
		}
	}
	if total > tenant.Tier2LimitMinor && tenant.Tier2LimitMinor > 0 {
		res.Notes = append(res.Notes, "Above the amount the business lets the system confirm on its own; a person would approve it.")
		cp.AutoQuotable = false
	}
	res.Lines, res.TotalMinor, res.TaxMinor, res.Deposit, res.Currency = lines, total, taxMinor, deposit, currency
	res.Instant = cat.AutoQuotable && cp.AutoQuotable
	return res, nil
}
