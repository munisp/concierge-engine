package domain

import (
	"context"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func TestInvoicingList(t *testing.T) {
	if !ValidNIF("501964843") || ValidNIF("501964844") || ValidNIF("12345") {
		t.Fatal("NIF check")
	}
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	seedCatalog63(t, s, tenantID)
	_, f := deskPartner67(t, s, tenantID, "Invoice Hotel", "+31695557011", "inv-a", 40*24*time.Hour)
	if _, err := s.Invoicing.PutBilling(ctx, tenantID, "fin", model.BillingDetails{PartyID: f.PartnerID, LegalName: "Hotel Lda", TaxID: "PT501964844"}); err == nil {
		t.Fatal("bad NIF accepted")
	}
	if _, err := s.Invoicing.PutBilling(ctx, tenantID, "fin", model.BillingDetails{PartyID: f.PartnerID, LegalName: "Hotel Invoice Lda", TaxID: "PT 501964843"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Invoicing.PutRef(ctx, tenantID, "fin", model.InvoiceRef{DocKind: "statement", DocID: f.ID, Number: "FT 2027/1", IssuedOn: "2027-01-05"}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Store.Folios().Get(ctx, tenantID, f.ID)
	l, err := s.Invoicing.List(ctx, tenantID, got.Period)
	if err != nil {
		t.Fatal(err)
	}
	var row *InvoiceRow
	for i := range l.Rows {
		if l.Rows[i].DocID == f.ID {
			row = &l.Rows[i]
		}
	}
	if row == nil || row.TaxID != "501964843" || row.Invoice != "FT 2027/1" || row.NetMinor+row.VATMinor != row.TotalMinor || row.TotalMinor != got.TotalMinor {
		t.Fatalf("row: %+v (folio total %d)", row, got.TotalMinor)
	}
	csv, _ := s.Invoicing.CSV(ctx, tenantID, got.Period)
	if len(csv) < 2 || csv[0][3] != "nif" {
		t.Fatalf("csv: %v", csv)
	}
}
