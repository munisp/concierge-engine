package domain

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/partnerbridge"
)

type fakeFleets struct {
	mu    sync.Mutex
	calls []partnerbridge.FleetRequest
	fail  error
}

func (f *fakeFleets) Provision(_ context.Context, in partnerbridge.FleetRequest) (*partnerbridge.FleetGrant, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return nil, f.fail
	}
	f.calls = append(f.calls, in)
	return &partnerbridge.FleetGrant{FleetID: in.FleetID, Market: in.Market, Created: len(f.calls) == 1,
		KeyID: "k" + string(rune('0'+len(f.calls))), APIKey: "lvk_secret_" + string(rune('0'+len(f.calls)))}, nil
}

func TestApprovedBusinessGetsItsOwnLiveryOSFleet(t *testing.T) {
	mailURL, _ := fakeMail(t)
	_, client := newFakeKC(t)
	now := time.Now()
	s := testServices(t, Deps{EmailURL: mailURL, Registrar: client, TripSecret: "x", ConsoleBase: "https://c.example",
		Now: func() time.Time { return now }})
	ctx := context.Background()
	fleets := &fakeFleets{}
	attached := map[string]string{}
	linker, err := NewLiveryOSLinker(s, fleets, "seal-me", func(biz, key, market string) error {
		attached[biz] = key + "/" + market
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s.LiveryOS = linker

	r, err := s.Registrations.CreateDirect(ctx, RegistrationInput{BusinessName: "Tejo Cars", Country: "PT",
		OwnerName: "Rui Sá", Email: "rui@tejo.example"})
	if err != nil {
		t.Fatal(err)
	}
	if r.LiveryOSStatus != "connected: fleet ce_tejo_cars (PT)" {
		t.Fatalf("status: %q", r.LiveryOSStatus)
	}
	if len(fleets.calls) != 1 || fleets.calls[0].CEBusinessID != r.TenantID || fleets.calls[0].Name != "Tejo Cars" {
		t.Fatalf("provision call: %+v", fleets.calls)
	}
	if attached[r.TenantID] != "lvk_secret_1/PT" || linker.KeyFor(r.TenantID) != "lvk_secret_1" {
		t.Fatalf("not wired into farm-in: %v", attached)
	}
	// Stored sealed, never in clear; the status list carries no key.
	stored, _ := s.Store.LiveryOSLinks().Get(ctx, r.TenantID)
	if stored.SealedKey == "" || strings.Contains(stored.SealedKey, "lvk_secret") {
		t.Fatalf("key not sealed: %+v", stored)
	}
	st, _ := linker.Status(ctx)
	if len(st) != 1 || st[0].SealedKey != "" || st[0].FleetID != "ce_tejo_cars" {
		t.Fatalf("status list: %+v", st)
	}
	if id, ok := linker.BusinessForFleet(ctx, "ce_tejo_cars"); !ok || id != r.TenantID {
		t.Fatal("fleet label does not map back to the business")
	}

	// Connect again: same fleet, new key.
	if _, err := linker.Connect(ctx, r.TenantID); err != nil || linker.KeyFor(r.TenantID) != "lvk_secret_2" {
		t.Fatalf("reconnect: %v %q", err, linker.KeyFor(r.TenantID))
	}
	if fleets.calls[1].FleetID != "ce_tejo_cars" {
		t.Fatalf("reconnect fleet: %+v", fleets.calls[1])
	}

	// A restart loads the pairing back from the store.
	attached2 := map[string]string{}
	l2, _ := NewLiveryOSLinker(s, fleets, "seal-me", func(biz, key, market string) error { attached2[biz] = key; return nil })
	if n, errs := l2.LoadAll(ctx); n != 1 || len(errs) != 0 || attached2[r.TenantID] != "lvk_secret_2" {
		t.Fatalf("load: %d %v %v", n, errs, attached2)
	}
	// With another seal secret the stored key is unreadable: reported, not used.
	l3, _ := NewLiveryOSLinker(s, fleets, "other", func(string, string, string) error { return nil })
	if n, errs := l3.LoadAll(ctx); n != 0 || len(errs) != 1 {
		t.Fatalf("wrong seal secret loaded: %d %v", n, errs)
	}

	// A business in a currency LiveryOS does not serve is created but not connected.
	us, err := s.Registrations.CreateDirect(ctx, RegistrationInput{BusinessName: "Hudson Cars", Country: "US",
		OwnerName: "Amy Lee", Email: "amy@hudson.example"})
	if err != nil || !strings.HasPrefix(us.LiveryOSStatus, "not connected: LiveryOS does not take businesses that work in USD") {
		t.Fatalf("US business: %v %q", err, us.LiveryOSStatus)
	}
	// LiveryOS down: the business still exists, the reason is kept.
	fleets.fail = errors.New("LiveryOS could not be reached: timeout")
	ng, err := s.Registrations.CreateDirect(ctx, RegistrationInput{BusinessName: "Ikoyi Rides", Country: "NG",
		OwnerName: "Ada Obi", Email: "ada@ikoyi.example"})
	if err != nil || ng.TenantID == "" || ng.LiveryOSStatus != "not connected: LiveryOS could not be reached: timeout" {
		t.Fatalf("LiveryOS down: %v %+v", err, ng)
	}
}

func TestFleetIDFor(t *testing.T) {
	for in, want := range map[string]string{"tejo-cars": "ce_tejo_cars", "Ikoyi Rides 2": "ce_ikoyi_rides_2",
		strings.Repeat("a", 60): "ce_" + strings.Repeat("a", 45)} {
		if got := FleetIDFor(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}
