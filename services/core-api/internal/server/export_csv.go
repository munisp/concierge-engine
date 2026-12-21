package server

// CSV export of the console's lists (DDPortugal CRM-05, 2026-12-21).
//
//	GET /v1/export/{list}    list = clients | bookings | leads | partners | cancellations
//
// Owner only (tenantctx.ownerOnly): a list of clients is personal data in bulk. Columns are the list's own
// fields; nested values are written as JSON. Cells that a spreadsheet would run as a formula are prefixed
// with ' (phone numbers such as +351… are left alone).

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
)

const exportRowLimit = 50000

func (h *handlers) registerExportCSV(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/export/all", h.exportAll) // DDPortugal NFR-11
	mux.HandleFunc("GET /v1/export/{list}", h.exportCSV)
}

func (h *handlers) exportCSV(w http.ResponseWriter, r *http.Request) {
	ctx, tenantID, list := r.Context(), tenantOf(r), r.PathValue("list")
	var rows any
	var err error
	switch list {
	case "clients":
		rows, err = h.svc.Store.Clients().List(ctx, tenantID, exportRowLimit)
	case "bookings":
		rows, _, err = h.svc.Dispatch.Bookings(ctx, tenantID, exportRowLimit, 0)
	case "leads":
		rows, err = h.svc.Leads.List(ctx, tenantID, "", "", exportRowLimit)
	case "partners":
		rows, err = h.svc.Partners.List(ctx, tenantID)
	case "cancellations":
		rows, err = h.svc.Cancellations.List(ctx, tenantID)
	case "profit": // DDPortugal FIN-03: one row per booking, ?from=&to= as on the profit report
		from, to, perr := period(r)
		if perr != nil {
			httpx.WriteError(w, perr)
			return
		}
		rows, err = h.svc.Profit.Bookings(ctx, tenantID, from, to)
	case "costs": // every cost and extra typed in
		rows, err = h.svc.Store.Money().List(ctx, tenantID, "")
	default:
		httpx.WriteError(w, httpx.ErrNotFound)
		return
	}
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	header, records, err := toRecords(rows)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.csv"`, list, time.Now().UTC().Format("2006-01-02")))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("\ufeff")) // so Excel reads the accents in Portuguese names
	cw := csv.NewWriter(w)
	_ = cw.Write(header)
	_ = cw.WriteAll(records)
}

// toRecords turns any list of structs into a header (id first, then the rest in order) and rows.
func toRecords(rows any) ([]string, [][]string, error) {
	raw, err := json.Marshal(rows)
	if err != nil {
		return nil, nil, err
	}
	var objs []map[string]any
	if err := json.Unmarshal(raw, &objs); err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	cols := []string{}
	for _, o := range objs {
		for k := range o {
			if !seen[k] && k != "tenant_id" {
				seen[k] = true
				cols = append(cols, k)
			}
		}
	}
	sort.Slice(cols, func(i, j int) bool {
		if (cols[i] == "id") != (cols[j] == "id") {
			return cols[i] == "id"
		}
		return cols[i] < cols[j]
	})
	out := make([][]string, 0, len(objs))
	for _, o := range objs {
		rec := make([]string, len(cols))
		for i, c := range cols {
			rec[i] = csvCell(o[c])
		}
		out = append(out, rec)
	}
	return cols, out, nil
}

func csvCell(v any) string {
	var s string
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		s = x
	case float64:
		s = strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", x), "0"), ".")
	case bool:
		s = fmt.Sprint(x)
	default:
		b, _ := json.Marshal(x)
		s = string(b)
	}
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '@', '\t', '\r':
		return "'" + s
	case '+', '-':
		if len(s) == 1 || s[1] < '0' || s[1] > '9' {
			return "'" + s
		}
	}
	return s
}
