package partnerbridge

// Farm-in projection: verified LiveryOS webhook events (booking.created,
// trip.assigned, invoice.paid) are folded into CE's view of each farmed-in
// booking. The Receiver guarantees authenticity + exactly-once; THIS layer
// guarantees coherence — the honest state machine:
//
//   - Replays are idempotent: the same fact twice is a no-op, never an
//     error (at-least-once delivery means replays are normal).
//   - Contradictions are conflicts: same booking_id carrying a DIFFERENT
//     fact (amount, currency, driver, invoice) means the stream is
//     inconsistent — refuse loudly, never silently overwrite.
//   - Ordering is enforced: a trip cannot settle before it is assigned;
//     an assignment cannot land before the booking exists.
//   - The money thread is checked: invoice.paid must settle exactly the
//     amount/currency the booking carried — anything else is refused.

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

func unmarshalPayload(ev *Event, v any) error {
	if err := json.Unmarshal(ev.Payload, v); err != nil {
		return fmt.Errorf("%w: %s payload malformed: %v", ErrProjectionConflict, ev.Type, err)
	}
	return nil
}

var (
	// ErrProjectionConflict: the event contradicts recorded state.
	ErrProjectionConflict = errors.New("partnerbridge: projection conflict")
	// ErrProjectionOrder: the event arrived before its precondition.
	ErrProjectionOrder = errors.New("partnerbridge: projection order violation")
)

// FarmInStatus is CE's view of a farmed-in booking's lifecycle.
type FarmInStatus string

const (
	FarmInCreated  FarmInStatus = "booking_created"
	FarmInAssigned FarmInStatus = "trip_assigned"
	FarmInSettled  FarmInStatus = "settled"
)

// FarmInProjection is the folded state for one LiveryOS booking.
type FarmInProjection struct {
	BookingID    string       `json:"booking_id"`
	Tenant       string       `json:"tenant"`
	QuoteID      string       `json:"quote_id"`
	AmountMinor  int64        `json:"amount_minor"`
	Currency     string       `json:"currency"`
	DriverID     string       `json:"driver_id,omitempty"`
	VehiclePlate string       `json:"vehicle_plate,omitempty"`
	InvoiceID    string       `json:"invoice_id,omitempty"`
	Status       FarmInStatus `json:"status"`
}

// StatementProjection is CE's view of one LiveryOS affiliate settlement
// statement (weekly job on the LiveryOS side, delivered as
// affiliate.statement_ready). Nets are per-currency and NEVER blended.
type StatementProjection struct {
	StatementID   string           `json:"statement_id"`
	Tenant        string           `json:"tenant"`
	PartnerRef    string           `json:"partner_ref"`
	LineCount     int              `json:"line_count"`
	UnpricedCount int              `json:"unpriced_count"`
	Nets          map[string]int64 `json:"nets"` // currency -> net minor
	Markdown      string           `json:"markdown"`
}

// ProjectionStore persists projections (Postgres in prod, map in tests).
type ProjectionStore interface {
	// GetFarmIn returns (projection, found).
	GetFarmIn(bookingID string) (*FarmInProjection, bool)
	PutFarmIn(p *FarmInProjection)
	// GetStatement returns (projection, found).
	GetStatement(statementID string) (*StatementProjection, bool)
	PutStatement(sp *StatementProjection)
}

// MapProjectionStore is an in-memory ProjectionStore for tests/dev.
type MapProjectionStore struct {
	mu         sync.Mutex
	data       map[string]*FarmInProjection
	statements map[string]*StatementProjection
}

func NewMapProjectionStore() *MapProjectionStore {
	return &MapProjectionStore{
		data:       map[string]*FarmInProjection{},
		statements: map[string]*StatementProjection{},
	}
}

func (m *MapProjectionStore) GetFarmIn(id string) (*FarmInProjection, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.data[id]
	if !ok {
		return nil, false
	}
	cp := *p
	return &cp, true
}

func (m *MapProjectionStore) PutFarmIn(p *FarmInProjection) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *p
	m.data[p.BookingID] = &cp
}

func (m *MapProjectionStore) GetStatement(id string) (*StatementProjection, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sp, ok := m.statements[id]
	if !ok {
		return nil, false
	}
	cp := *sp
	return &cp, true
}

func (m *MapProjectionStore) PutStatement(sp *StatementProjection) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *sp
	m.statements[sp.StatementID] = &cp
}

func netsEqual(a, b map[string]int64) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

// Projector folds verified events into the projection store.
type Projector struct {
	store ProjectionStore
}

func NewProjector(store ProjectionStore) (*Projector, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: projection store required — a projection without durability silently loses farmed-in state", ErrNotConfigured)
	}
	return &Projector{store: store}, nil
}

// Store exposes the underlying store (read-side queries, admin views).
func (p *Projector) Store() ProjectionStore { return p.store }

// Apply folds one verified, deduplicated event. Replays of facts already
// recorded are no-ops; contradictions return ErrProjectionConflict;
// precondition violations return ErrProjectionOrder.
func (p *Projector) Apply(ev *Event) error {
	switch ev.Type {
	case "booking.created":
		var pl struct {
			BookingID   string `json:"booking_id"`
			QuoteID     string `json:"quote_id"`
			AmountMinor int64  `json:"amount_minor"`
			Currency    string `json:"currency"`
		}
		if err := unmarshalPayload(ev, &pl); err != nil {
			return err
		}
		if pl.BookingID == "" || pl.QuoteID == "" || pl.AmountMinor <= 0 || pl.Currency == "" {
			return fmt.Errorf("%w: booking.created missing booking_id/quote_id/positive amount/currency", ErrProjectionConflict)
		}
		if existing, ok := p.store.GetFarmIn(pl.BookingID); ok {
			if existing.QuoteID == pl.QuoteID &&
				existing.AmountMinor == pl.AmountMinor &&
				existing.Currency == pl.Currency &&
				existing.Tenant == ev.Tenant {
				return nil // idempotent replay
			}
			return fmt.Errorf("%w: booking %s re-created with different facts", ErrProjectionConflict, pl.BookingID)
		}
		p.store.PutFarmIn(&FarmInProjection{
			BookingID: pl.BookingID, Tenant: ev.Tenant,
			QuoteID: pl.QuoteID, AmountMinor: pl.AmountMinor,
			Currency: pl.Currency, Status: FarmInCreated,
		})
		return nil

	case "trip.assigned":
		var pl struct {
			BookingID    string `json:"booking_id"`
			DriverID     string `json:"driver_id"`
			VehiclePlate string `json:"vehicle_plate"`
		}
		if err := unmarshalPayload(ev, &pl); err != nil {
			return err
		}
		if pl.BookingID == "" || pl.DriverID == "" {
			return fmt.Errorf("%w: trip.assigned missing booking_id/driver_id", ErrProjectionConflict)
		}
		existing, ok := p.store.GetFarmIn(pl.BookingID)
		if !ok {
			return fmt.Errorf("%w: assignment for unknown booking %s", ErrProjectionOrder, pl.BookingID)
		}
		switch existing.Status {
		case FarmInCreated:
			existing.DriverID = pl.DriverID
			existing.VehiclePlate = pl.VehiclePlate
			existing.Status = FarmInAssigned
			p.store.PutFarmIn(existing)
			return nil
		case FarmInAssigned:
			if existing.DriverID == pl.DriverID &&
				existing.VehiclePlate == pl.VehiclePlate {
				return nil // idempotent replay
			}
			return fmt.Errorf("%w: booking %s reassigned to a different driver — LiveryOS requires a cancel first, the stream is inconsistent", ErrProjectionConflict, pl.BookingID)
		default:
			return fmt.Errorf("%w: booking %s already settled, cannot assign", ErrProjectionOrder, pl.BookingID)
		}

	case "invoice.paid":
		var pl struct {
			InvoiceID   string `json:"invoice_id"`
			BookingID   string `json:"booking_id"`
			AmountMinor int64  `json:"amount_minor"`
			Currency    string `json:"currency"`
		}
		if err := unmarshalPayload(ev, &pl); err != nil {
			return err
		}
		if pl.BookingID == "" || pl.InvoiceID == "" {
			return fmt.Errorf("%w: invoice.paid missing booking_id/invoice_id", ErrProjectionConflict)
		}
		existing, ok := p.store.GetFarmIn(pl.BookingID)
		if !ok {
			return fmt.Errorf("%w: settlement for unknown booking %s", ErrProjectionOrder, pl.BookingID)
		}
		if existing.Status == FarmInSettled {
			if existing.InvoiceID == pl.InvoiceID {
				return nil // idempotent replay
			}
			return fmt.Errorf("%w: booking %s settled twice on different invoices", ErrProjectionConflict, pl.BookingID)
		}
		if existing.Status != FarmInAssigned {
			return fmt.Errorf("%w: booking %s is %s — only an assigned trip can settle", ErrProjectionOrder, pl.BookingID, existing.Status)
		}
		// the money thread: settlement must match the booked amount exactly
		if pl.AmountMinor != existing.AmountMinor || pl.Currency != existing.Currency {
			return fmt.Errorf("%w: booking %s settled %d %s but booked %d %s — money thread broken", ErrProjectionConflict, pl.BookingID,
				pl.AmountMinor, pl.Currency, existing.AmountMinor, existing.Currency)
		}
		existing.InvoiceID = pl.InvoiceID
		existing.Status = FarmInSettled
		p.store.PutFarmIn(existing)
		return nil

	case "trip.status_changed":
		var pl struct {
			BookingID string `json:"booking_id"`
			Status    string `json:"status"`
		}
		if err := unmarshalPayload(ev, &pl); err != nil {
			return err
		}
		if pl.BookingID == "" {
			return fmt.Errorf("%w: trip.status_changed missing booking_id", ErrProjectionConflict)
		}
		existing, ok := p.store.GetFarmIn(pl.BookingID)
		if !ok {
			return fmt.Errorf("%w: status change for unknown booking %s", ErrProjectionOrder, pl.BookingID)
		}
		if existing.Status == FarmInSettled {
			return fmt.Errorf("%w: booking %s already settled, cannot status-change", ErrProjectionOrder, pl.BookingID)
		}
		// Micro-transitions are recorded in the event stream but do not
		// mutate the FarmInProjection (which tracks coarse lifecycle).
		return nil

	case "affiliate.statement_ready":
		var pl struct {
			PartnerRef    string           `json:"partner_ref"`
			StatementID   string           `json:"statement_id"`
			LineCount     int              `json:"line_count"`
			UnpricedLines []string         `json:"unpriced_lines"`
			Nets          map[string]int64 `json:"nets"`
			Markdown      string           `json:"markdown"`
		}
		if err := unmarshalPayload(ev, &pl); err != nil {
			return err
		}
		if pl.StatementID == "" || pl.PartnerRef == "" {
			return fmt.Errorf("%w: affiliate.statement_ready missing statement_id/partner_ref", ErrProjectionConflict)
		}
		if existing, ok := p.store.GetStatement(pl.StatementID); ok {
			// deterministic statement ids: a replay of the SAME content is
			// an idempotent no-op; the same id with different money is a
			// contradiction — loud, never silently overwritten.
			if existing.PartnerRef == pl.PartnerRef &&
				existing.LineCount == pl.LineCount &&
				netsEqual(existing.Nets, pl.Nets) {
				return nil
			}
			return fmt.Errorf("%w: statement %s re-delivered with different content", ErrProjectionConflict, pl.StatementID)
		}
		p.store.PutStatement(&StatementProjection{
			StatementID:   pl.StatementID,
			Tenant:        ev.Tenant,
			PartnerRef:    pl.PartnerRef,
			LineCount:     pl.LineCount,
			UnpricedCount: len(pl.UnpricedLines),
			Nets:          pl.Nets,
			Markdown:      pl.Markdown,
		})
		return nil
	}
	return fmt.Errorf("%w: topic %q is not projectable", ErrUnknownTopic, ev.Type)
}
