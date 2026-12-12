package domain

// Phase 78: GroundAlliance → concierge-engine tenant migration tooling.
//
// Business goal: move existing GA operators onto CE (+ LiveryOS on the
// supply side) without hand-keying every brand, rate, area and client.
// The operator exports their GA account into the canonical bundle below
// (JSON) and posts it to POST /v1/platform/migrate/ga. The import is
//   - dry-run by default: validates and reports what WOULD be created,
//     writes nothing; commit requires dry_run=false explicitly;
//   - idempotent: an existing tenant slug is adopted (never duplicated),
//     clients resolve by phone/email, so a re-run after a partial
//     failure converges instead of doubling records;
//   - honest: every entity lands in the report as created / adopted /
//     skipped with a reason; nothing is silently dropped;
//   - currency-safe: money arrives as integer minor units and any
//     service whose currency disagrees with the tenant currency is
//     rejected — currencies are never blended or converted (§money).

import (
	"context"
	"fmt"
	"strings"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// GABundle is the canonical GA export the migrator consumes.
type GABundle struct {
	Tenant  GATenant    `json:"tenant"`
	Service []GAService `json:"services"`
	Areas   []GAArea    `json:"areas"`
	Clients []GAClient  `json:"clients"`
	// Site seeds the v3 site engine (optional): theme preset, locales,
	// hero variant — validated by the same WriteSiteConfig gates as the
	// console, so a migrated site can never be invalid.
	Site *model.SiteConfig `json:"site,omitempty"`
}

type GATenant struct {
	Slug      string         `json:"slug"`
	Name      string         `json:"name"`
	Archetype string         `json:"archetype,omitempty"` // default smb — GA migrants are operators
	Brand     map[string]any `json:"brand,omitempty"`
	Currency  string         `json:"currency"` // EUR | NGN
	Country   string         `json:"country"`  // PT | NG | …
	Timezone  string         `json:"timezone,omitempty"`
}

type GAService struct {
	Name         string            `json:"name"`
	Vertical     string            `json:"vertical"` // must be a CE vertical
	BaseMinor    int64             `json:"base_minor"`
	Currency     string            `json:"currency"`
	PerKMMinor   int64             `json:"per_km_minor,omitempty"`
	PerHourMinor int64             `json:"per_hour_minor,omitempty"`
	AutoQuotable bool              `json:"auto_quotable,omitempty"`
	NameI18n     map[string]string `json:"name_i18n,omitempty"`
	DescI18n     map[string]string `json:"desc_i18n,omitempty"`
}

type GAArea struct {
	Name     string            `json:"name"`
	Polygon  [][2]float64      `json:"polygon"`
	NameI18n map[string]string `json:"name_i18n,omitempty"`
}

type GAClient struct {
	FullName string   `json:"full_name,omitempty"`
	Phone    string   `json:"phone,omitempty"`
	Email    string   `json:"email,omitempty"`
	VIPFlags []string `json:"vip_flags,omitempty"`
}

// GAReportItem is one entity's fate in the import.
type GAReportItem struct {
	Kind   string `json:"kind"`   // tenant | service | area | client | site
	Name   string `json:"name"`   // slug / service name / area name / phone-or-email
	Action string `json:"action"` // created | adopted | would_create | skipped | rejected
	Reason string `json:"reason,omitempty"`
}

type GAReport struct {
	DryRun bool           `json:"dry_run"`
	Tenant string         `json:"tenant_slug"`
	Items  []GAReportItem `json:"items"`
	// Counts by action for a quick operator read.
	Created     int `json:"created"`
	Adopted     int `json:"adopted"`
	WouldCreate int `json:"would_create"`
	Skipped     int `json:"skipped"`
	Rejected    int `json:"rejected"`
}

func (r *GAReport) add(kind, name, action, reason string) {
	r.Items = append(r.Items, GAReportItem{Kind: kind, Name: name, Action: action, Reason: reason})
	switch action {
	case "created":
		r.Created++
	case "adopted":
		r.Adopted++
	case "would_create":
		r.WouldCreate++
	case "skipped":
		r.Skipped++
	case "rejected":
		r.Rejected++
	}
}

// ImportGA validates the whole bundle, then (unless dry-run) applies it.
// A bundle with ANY rejected entity still imports the rest — the report
// tells the operator exactly what to fix and re-post (idempotent).
func (svc *TenantService) ImportGA(ctx context.Context, b *GABundle, dryRun bool) (*GAReport, error) {
	rep := &GAReport{DryRun: dryRun, Tenant: b.Tenant.Slug}
	if b.Tenant.Slug == "" || b.Tenant.Name == "" {
		return nil, httpx.ErrValidation
	}
	b.Tenant.Slug = strings.ToLower(strings.TrimSpace(b.Tenant.Slug))
	ccy := strings.ToUpper(b.Tenant.Currency)
	if ccy != "EUR" && ccy != "NGN" {
		return nil, fmt.Errorf("%w: tenant currency must be EUR or NGN", httpx.ErrValidation)
	}
	country := strings.ToUpper(b.Tenant.Country)
	if country == "" {
		return nil, fmt.Errorf("%w: tenant country required (drives stock imagery + tax)", httpx.ErrValidation)
	}

	// Validate every entity up front; rejected ones are reported, not fatal.
	type okService struct{ in GAService }
	validServices := make([]GAService, 0, len(b.Service))
	for _, s := range b.Service {
		switch {
		case s.Name == "" || s.Vertical == "":
			rep.add("service", s.Name, "rejected", "name and vertical required")
		case strings.ToUpper(s.Currency) != ccy:
			rep.add("service", s.Name, "rejected", "currency "+s.Currency+" != tenant currency "+ccy+" (never blended)")
		case s.BaseMinor <= 0:
			rep.add("service", s.Name, "rejected", "base_minor must be positive minor units")
		default:
			validServices = append(validServices, s)
		}
	}
	validAreas := make([]GAArea, 0, len(b.Areas))
	for _, a := range b.Areas {
		if a.Name == "" || len(a.Polygon) < 3 {
			rep.add("area", a.Name, "rejected", "name + polygon (>=3 points) required")
			continue
		}
		validAreas = append(validAreas, a)
	}
	validClients := make([]GAClient, 0, len(b.Clients))
	for _, c := range b.Clients {
		if c.Phone == "" && c.Email == "" {
			rep.add("client", c.FullName, "rejected", "phone or email required (resolve key)")
			continue
		}
		validClients = append(validClients, c)
	}

	// Tenant: adopt an existing slug (idempotent re-run) or create.
	var t *model.Tenant
	tenantAdopted := false
	existing, err := svc.List(ctx)
	if err != nil {
		return nil, err
	}
	for i := range existing {
		if existing[i].Slug == b.Tenant.Slug {
			t = &existing[i]
			break
		}
	}
	if t != nil {
		tenantAdopted = true
		rep.add("tenant", t.Slug, "adopted", "slug already exists — importing into it")
	} else if dryRun {
		rep.add("tenant", b.Tenant.Slug, "would_create", "")
	} else {
		arch := b.Tenant.Archetype
		if arch == "" {
			arch = "smb" // GA migrants are operating businesses, not new entrants
		}
		nt := &model.Tenant{
			Slug: b.Tenant.Slug, Name: b.Tenant.Name, Archetype: arch,
			Brand: b.Tenant.Brand,
		}
		nt.PricingRules.Currency = ccy
		nt.TaxConfig.Country = country
		created, err := svc.Create(ctx, nt)
		if err != nil {
			return nil, err
		}
		t = created
		rep.add("tenant", t.Slug, "created", "")
	}

	tenantRef := b.Tenant.Slug
	if t != nil {
		tenantRef = t.ID
	}

	// Existing names make services/areas idempotent on re-run — GA
	// operators re-export and re-post; convergence, not duplication.
	existingServices := map[string]bool{}
	existingAreas := map[string]bool{}
	if t != nil && !dryRun {
		if svcs, err := svc.s.Catalog.List(ctx, t.ID); err == nil {
			for _, s := range svcs {
				existingServices[strings.ToLower(s.Name)] = true
			}
		}
		if areas, err := svc.s.Geo.Areas(ctx, t.ID); err == nil {
			for _, a := range areas {
				existingAreas[strings.ToLower(a.Name)] = true
			}
		}
	}

	for _, s := range validServices {
		if dryRun {
			rep.add("service", s.Name, "would_create", "")
			continue
		}
		if existingServices[strings.ToLower(s.Name)] {
			rep.add("service", s.Name, "adopted", "already in catalog")
			continue
		}
		if _, err := svc.s.Catalog.Add(ctx, &model.CatalogService{
			TenantID: t.ID, Vertical: s.Vertical, Name: s.Name,
			BaseMinor: s.BaseMinor, Currency: ccy,
			PerKMMinor: s.PerKMMinor, PerHourMinor: s.PerHourMinor,
			AutoQuotable: s.AutoQuotable, Active: true,
			NameI18n: s.NameI18n, DescI18n: s.DescI18n,
		}); err != nil {
			rep.add("service", s.Name, "rejected", err.Error())
			continue
		}
		rep.add("service", s.Name, "created", "")
	}
	for _, a := range validAreas {
		if dryRun {
			rep.add("area", a.Name, "would_create", "")
			continue
		}
		if existingAreas[strings.ToLower(a.Name)] {
			rep.add("area", a.Name, "adopted", "already on file")
			continue
		}
		if _, err := svc.s.Geo.CreateArea(ctx, t.ID, a.Name, a.Polygon, a.NameI18n); err != nil {
			rep.add("area", a.Name, "rejected", err.Error())
			continue
		}
		rep.add("area", a.Name, "created", "")
	}
	for _, c := range validClients {
		key := c.Phone
		if key == "" {
			key = c.Email
		}
		if dryRun {
			rep.add("client", key, "would_create", "")
			continue
		}
		res, err := svc.s.Clients.Resolve(ctx, t.ID, c.Phone, c.Email, c.FullName)
		if err != nil {
			rep.add("client", key, "rejected", err.Error())
			continue
		}
		if res.IsNew {
			rep.add("client", key, "created", "")
		} else {
			rep.add("client", key, "adopted", "already on file")
		}
	}

	// Site seed: validated by the same gates as the console write path.
	if b.Site != nil {
		if dryRun {
			rep.add("site", tenantRef, "would_create", "site_config seed")
		} else {
			t.SiteConfig = *b.Site
			if _, err := svc.UpdateConfig(ctx, t); err != nil {
				rep.add("site", tenantRef, "rejected", err.Error())
			} else if tenantAdopted {
				rep.add("site", tenantRef, "adopted", "site_config re-seeded")
			} else {
				rep.add("site", tenantRef, "created", "site_config seeded")
			}
		}
	}
	return rep, nil
}
