package domain

// DDPortugal KPI-02 / KPI-05 (2026-12-30): enquiry-to-confirmation by channel, how fast each channel is
// answered and confirmed, how much of the work the system does on its own (prices quoted automatically) and
// how often confirmed bookings had to be changed by hand. Derived on read from requests, quotes, bookings,
// amendments and leads; nothing is stored.

import (
	"context"
	"sort"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

type ChannelRow struct {
	Channel        string           `json:"channel"`
	Kind           string           `json:"kind"` // partner | direct
	Leads          int              `json:"leads"`
	LeadsConverted int              `json:"leads_converted"`
	Enquiries      int              `json:"enquiries"`
	Quoted         int              `json:"quoted"`
	QuotedAuto     int              `json:"quoted_auto"` // priced by the system with no person involved
	Confirmed      int              `json:"confirmed"`
	Cancelled      int              `json:"cancelled"`
	ConversionPct  float64          `json:"conversion_pct"`           // confirmed / enquiries
	MedianQuoteMin float64          `json:"median_minutes_to_quote"`  // enquiry -> first price
	MedianConfMin  float64          `json:"median_minutes_to_confirm"` // enquiry -> confirmed booking
	ChangedByHand  int              `json:"bookings_changed_by_hand"` // confirmed bookings with at least one change
	Changes        int              `json:"changes"`
	Revenue        map[string]int64 `json:"revenue_minor"` // confirmed, by currency (never blended)
}

type ChannelReport struct {
	From time.Time    `json:"from"`
	To   time.Time    `json:"to"`
	Rows []ChannelRow `json:"rows"`
	// Truncated: more than the report reads at once; narrow the dates.
	Truncated bool `json:"truncated,omitempty"`
}

const channelReportMax = 20000

func (svc *Services) ChannelReport(ctx context.Context, tenantID string, from, to time.Time) (*ChannelReport, error) {
	reqs, err := svc.Store.Requests().Since(ctx, tenantID, from, channelReportMax+1)
	if err != nil {
		return nil, err
	}
	rep := &ChannelReport{From: from, To: to, Rows: []ChannelRow{}}
	if len(reqs) > channelReportMax {
		reqs, rep.Truncated = reqs[:channelReportMax], true
	}
	inRange := reqs[:0]
	for _, r := range reqs {
		if r.CreatedAt.Before(to) {
			inRange = append(inRange, r)
		}
	}
	reqs = inRange
	clientIDs, reqIDs := []string{}, make([]string, 0, len(reqs))
	seen := map[string]bool{}
	for _, r := range reqs {
		reqIDs = append(reqIDs, r.ID)
		if r.ClientID != "" && !seen[r.ClientID] {
			seen[r.ClientID] = true
			clientIDs = append(clientIDs, r.ClientID)
		}
	}
	first, err := svc.Store.Attribution().FirstChannels(ctx, tenantID, clientIDs)
	if err != nil {
		return nil, err
	}
	quotes := map[string][]model.Quote{}
	for i := 0; i < len(reqIDs); i += 1000 {
		j := min(i+1000, len(reqIDs))
		qs, err := svc.Store.Quotes().ForRequests(ctx, tenantID, reqIDs[i:j])
		if err != nil {
			return nil, err
		}
		for _, q := range qs {
			quotes[q.RequestID] = append(quotes[q.RequestID], q)
		}
	}
	bookings, err := svc.Store.Bookings().List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	byReq := map[string]model.Booking{}
	for _, b := range bookings {
		byReq[b.RequestID] = b
	}
	changes, err := svc.Store.Amendments().CountSince(ctx, tenantID, from)
	if err != nil {
		return nil, err
	}
	partners := map[string]model.Partner{}
	if ps, err := svc.Store.Partners().List(ctx, tenantID); err == nil {
		for _, p := range ps {
			partners[p.ID] = p
		}
	}
	rows := map[string]*ChannelRow{}
	row := func(name, kind string) *ChannelRow {
		r := rows[name]
		if r == nil {
			r = &ChannelRow{Channel: name, Kind: kind, Revenue: map[string]int64{}}
			rows[name] = r
		}
		return r
	}
	toQuote, toConf := map[string][]float64{}, map[string][]float64{}
	for _, r := range reqs {
		name, kind := channelName(r, partners, first)
		cr := row(name, kind)
		cr.Enquiries++
		if r.State == model.StateCancelled {
			cr.Cancelled++
		}
		if qs := quotes[r.ID]; len(qs) > 0 {
			cr.Quoted++
			firstQ := qs[0]
			for _, q := range qs {
				if q.CreatedAt.Before(firstQ.CreatedAt) {
					firstQ = q
				}
			}
			if firstQ.Origin == "INSTANT" {
				cr.QuotedAuto++
			}
			toQuote[name] = append(toQuote[name], firstQ.CreatedAt.Sub(r.CreatedAt).Minutes())
		}
		if b, ok := byReq[r.ID]; ok {
			cr.Confirmed++
			toConf[name] = append(toConf[name], b.CreatedAt.Sub(r.CreatedAt).Minutes())
			if n := changes[b.ID]; n > 0 {
				cr.ChangedByHand++
				cr.Changes += n
			}
			if q := latestQuote(quotes[r.ID]); q != nil {
				cr.Revenue[q.Currency] += q.TotalMinor
			}
		}
	}
	if leads, err := svc.Store.Leads().List(ctx, tenantID, channelReportMax); err == nil {
		for _, l := range leads {
			if l.CreatedAt.Before(from) || !l.CreatedAt.Before(to) {
				continue
			}
			ch := strings.ToLower(strings.TrimSpace(l.Channel))
			if ch == "" {
				ch = strings.ToLower(strings.TrimSpace(l.Source))
			}
			if ch == "" {
				ch = "not recorded"
			}
			cr := row(ch, "direct")
			cr.Leads++
			if l.Status == model.LeadStatusConverted {
				cr.LeadsConverted++
			}
		}
	}
	for name, r := range rows {
		if r.Enquiries > 0 {
			r.ConversionPct = float64(int(float64(r.Confirmed)/float64(r.Enquiries)*1000+0.5)) / 10
		}
		r.MedianQuoteMin = median(toQuote[name])
		r.MedianConfMin = median(toConf[name])
		rep.Rows = append(rep.Rows, *r)
	}
	sort.Slice(rep.Rows, func(i, j int) bool {
		if rep.Rows[i].Enquiries != rep.Rows[j].Enquiries {
			return rep.Rows[i].Enquiries > rep.Rows[j].Enquiries
		}
		return rep.Rows[i].Channel < rep.Rows[j].Channel
	})
	return rep, nil
}

func channelName(r model.ServiceRequest, partners map[string]model.Partner, first map[string][2]string) (string, string) {
	if r.SourcePartnerID != "" {
		if p, ok := partners[r.SourcePartnerID]; ok {
			return p.Name, "partner"
		}
		return "partner", "partner"
	}
	if fc, ok := first[r.ClientID]; ok {
		return classifyAcquisition(fc[0], fc[1]), "direct"
	}
	return "not recorded", "direct"
}

func latestQuote(qs []model.Quote) *model.Quote {
	var best *model.Quote
	for i := range qs {
		if best == nil || qs[i].Version > best.Version || (qs[i].Version == best.Version && qs[i].CreatedAt.After(best.CreatedAt)) {
			best = &qs[i]
		}
	}
	return best
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	sort.Float64s(v)
	m := v[len(v)/2]
	if len(v)%2 == 0 {
		m = (v[len(v)/2-1] + v[len(v)/2]) / 2
	}
	return float64(int(m*10+0.5)) / 10
}
