package domain

// Each business gets its own fleet on LiveryOS (2026-12-30).
//
// When the platform admin approves a business (or creates one directly), core-api asks LiveryOS to set up
// the business's own fleet and partner key, keeps the pairing in liveryos_links (the key sealed with
// AES-GCM), and wires it into farm-in at once: no server setting, no restart. "Connect to LiveryOS" on the
// Businesses page does the same for a business that was created before this existed or whose first try
// failed; a second connect re-keys the same fleet (LiveryOS revokes the old key).
//
// LiveryOS serves two markets: PT (EUR) and NG (NGN). A business in another currency is not connected.

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
	"concierge-engine/services/core-api/internal/partnerbridge"
)

// FleetProvisioner is LiveryOS's "set up a fleet" call (partnerbridge.Provisioner; a fake in tests).
type FleetProvisioner interface {
	Provision(ctx context.Context, in partnerbridge.FleetRequest) (*partnerbridge.FleetGrant, error)
}

// LiveryOSLinker owns the business <-> LiveryOS fleet pairing.
type LiveryOSLinker struct {
	s      *Services
	prov   FleetProvisioner
	attach func(tenantID, key, market string) error // wires the key into farm-in
	aead   cipher.AEAD
	mu     sync.RWMutex
	keys   map[string]string // business id -> its partner key (for the status poller)
}

// MarketForCurrency: LiveryOS's market for a business's currency ("" = LiveryOS does not serve it).
func MarketForCurrency(currency string) string {
	for m, c := range partnerbridge.MarketCurrency {
		if strings.EqualFold(c, currency) {
			return m
		}
	}
	return ""
}

// NewLiveryOSLinker: sealSecret is core-api's own secret (the one that signs links); the sealing key is
// derived from it, so the stored partner keys are useless without core-api's configuration.
func NewLiveryOSLinker(s *Services, prov FleetProvisioner, sealSecret string,
	attach func(tenantID, key, market string) error) (*LiveryOSLinker, error) {
	if prov == nil || attach == nil || sealSecret == "" {
		return nil, errors.New("liveryos linker: provisioner, attach and seal secret are required")
	}
	k := sha256.Sum256([]byte("ce-liveryos-link-v1:" + sealSecret))
	block, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &LiveryOSLinker{s: s, prov: prov, attach: attach, aead: aead, keys: map[string]string{}}, nil
}

func (l *LiveryOSLinker) seal(plain, tenantID string) string {
	nonce := make([]byte, l.aead.NonceSize())
	_, _ = rand.Read(nonce)
	return base64.RawStdEncoding.EncodeToString(l.aead.Seal(nonce, nonce, []byte(plain), []byte(tenantID)))
}

func (l *LiveryOSLinker) unseal(sealed, tenantID string) (string, error) {
	raw, err := base64.RawStdEncoding.DecodeString(sealed)
	if err != nil || len(raw) < l.aead.NonceSize() {
		return "", errors.New("sealed key unreadable")
	}
	n := l.aead.NonceSize()
	out, err := l.aead.Open(nil, raw[:n], raw[n:], []byte(tenantID))
	if err != nil {
		return "", errors.New("sealed key unreadable (core-api secret changed?) — connect the business again")
	}
	return string(out), nil
}

// FleetIDFor: LiveryOS tenant label for a business, from its slug ("tejo-cars" -> "ce_tejo_cars").
func FleetIDFor(slug string) string {
	b := strings.Builder{}
	for _, r := range strings.ToLower(slug) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	id := "ce_" + strings.Trim(b.String(), "_")
	if len(id) > 48 {
		id = strings.TrimRight(id[:48], "_")
	}
	return id
}

// Connect sets up (or re-keys) the business's own LiveryOS fleet and wires it in. The returned text says
// what happened in plain words; it goes on the registration and the Businesses page.
func (l *LiveryOSLinker) Connect(ctx context.Context, tenantID string) (*model.LiveryOSLink, error) {
	t, err := l.s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	market := MarketForCurrency(t.PricingRules.Currency)
	if market == "" {
		return nil, &FieldError{"liveryos", fmt.Sprintf("LiveryOS has fleets in euros and naira only; this business works in %s.", t.PricingRules.Currency)}
	}
	fleetID := FleetIDFor(t.Slug)
	if prev, err := l.s.Store.LiveryOSLinks().Get(ctx, tenantID); err == nil {
		fleetID, market = prev.FleetID, prev.Market // a re-connect keeps the same fleet
	}
	g, err := l.prov.Provision(ctx, partnerbridge.FleetRequest{FleetID: fleetID, Name: t.Name, Market: market, CEBusinessID: tenantID})
	if err != nil {
		return nil, &FieldError{"liveryos", err.Error()}
	}
	now := l.s.Now()
	link := &model.LiveryOSLink{TenantID: tenantID, FleetID: g.FleetID, Market: g.Market, KeyID: g.KeyID,
		SealedKey: l.seal(g.APIKey, tenantID), CreatedAt: now, UpdatedAt: now}
	if prev, err := l.s.Store.LiveryOSLinks().Get(ctx, tenantID); err == nil {
		link.CreatedAt = prev.CreatedAt
	}
	if err := l.s.Store.LiveryOSLinks().Put(ctx, link); err != nil {
		if errors.Is(err, httpx.ErrConflict) {
			return nil, &FieldError{"liveryos", "Another business already uses the LiveryOS fleet " + g.FleetID + "."}
		}
		return nil, err
	}
	if err := l.use(tenantID, g.APIKey, g.Market); err != nil {
		return nil, err
	}
	l.s.Events.Emit(ctx, tenantID, "tenant", tenantID, "tenant.liveryos_linked",
		map[string]any{"fleet_id": g.FleetID, "market": g.Market, "key_id": g.KeyID, "new_fleet": g.Created})
	return link, nil
}

func (l *LiveryOSLinker) use(tenantID, key, market string) error {
	if err := l.attach(tenantID, key, market); err != nil {
		return err
	}
	l.mu.Lock()
	l.keys[tenantID] = key
	l.mu.Unlock()
	return nil
}

// LoadAll wires every stored pairing in at start-up. Unreadable ones are reported, not fatal.
func (l *LiveryOSLinker) LoadAll(ctx context.Context) (int, []error) {
	links, err := l.s.Store.LiveryOSLinks().List(ctx)
	if err != nil {
		return 0, []error{err}
	}
	n, errs := 0, []error{}
	for _, lk := range links {
		key, err := l.unseal(lk.SealedKey, lk.TenantID)
		if err == nil {
			err = l.use(lk.TenantID, key, lk.Market)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("business %s: %w", lk.TenantID, err))
			continue
		}
		n++
	}
	return n, errs
}

// KeyFor: the business's own partner key ("" = it uses the default one).
func (l *LiveryOSLinker) KeyFor(tenantID string) string {
	if l == nil {
		return ""
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.keys[tenantID]
}

// BusinessForFleet: the business a LiveryOS fleet label belongs to (for events not tied to a booking).
func (l *LiveryOSLinker) BusinessForFleet(ctx context.Context, fleetID string) (string, bool) {
	if l == nil || fleetID == "" {
		return "", false
	}
	lk, err := l.s.Store.LiveryOSLinks().ByFleet(ctx, fleetID)
	if err != nil {
		return "", false
	}
	return lk.TenantID, true
}

// Status lists every pairing without the keys (for the Businesses page).
func (l *LiveryOSLinker) Status(ctx context.Context) ([]model.LiveryOSLink, error) {
	links, err := l.s.Store.LiveryOSLinks().List(ctx)
	for i := range links {
		links[i].SealedKey = ""
	}
	return links, err
}
