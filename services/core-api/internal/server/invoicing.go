package server

// DDPortugal FIN-07 (2026-12-30).
//
//	GET/PUT /v1/partners/{id}/billing          legal name, NIF, address
//	GET  /v1/folios/invoicing?period=YYYY-MM   statements and direct bookings to invoice
//	GET  /v1/export/invoicing?period=          the same as a CSV file
//	PUT  /v1/folios/invoice-ref                {doc_kind, doc_id, number, issued_on, provider, url}

import (
	"encoding/csv"
	"net/http"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
	"concierge-engine/services/core-api/internal/tenantctx"
)

func (h *handlers) registerInvoicing(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/partners/{id}/billing", h.billingGet)
	mux.HandleFunc("PUT /v1/partners/{id}/billing", h.billingPut)
	mux.HandleFunc("GET /v1/folios/invoicing", h.invoicingList)
	mux.HandleFunc("GET /v1/export/invoicing", h.invoicingCSV)
	mux.HandleFunc("PUT /v1/folios/invoice-ref", h.invoiceRefPut)
}

func (h *handlers) billingGet(w http.ResponseWriter, r *http.Request) {
	b, err := h.svc.Invoicing.Billing(r.Context(), tenantOf(r), r.PathValue("id"))
	replyCode(w, http.StatusOK, b, err)
}

func (h *handlers) billingPut(w http.ResponseWriter, r *http.Request) {
	var in model.BillingDetails
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	in.PartyID = r.PathValue("id")
	b, err := h.svc.Invoicing.PutBilling(r.Context(), tenantOf(r), tenantctx.Actor(r.Context()), in)
	replyCode(w, http.StatusOK, b, err)
}

func (h *handlers) invoicingList(w http.ResponseWriter, r *http.Request) {
	l, err := h.svc.Invoicing.List(r.Context(), tenantOf(r), r.URL.Query().Get("period"))
	replyCode(w, http.StatusOK, l, err)
}

func (h *handlers) invoicingCSV(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("period")
	rows, err := h.svc.Invoicing.CSV(r.Context(), tenantOf(r), p)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="invoicing-`+p+`.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.WriteAll(rows)
}

func (h *handlers) invoiceRefPut(w http.ResponseWriter, r *http.Request) {
	var in model.InvoiceRef
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	ref, err := h.svc.Invoicing.PutRef(r.Context(), tenantOf(r), tenantctx.Actor(r.Context()), in)
	replyCode(w, http.StatusOK, ref, err)
}
