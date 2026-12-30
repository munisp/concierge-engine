//go:build pg

package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"concierge-engine/services/core-api/internal/model"
)

func (p *postgres) Invoicing() InvoicingStore { return pgInvoicing{pgExperiences{p}} }

type pgInvoicing struct{ x pgExperiences } // shares the one-transaction helper

func (s pgInvoicing) PutBilling(ctx context.Context, b *model.BillingDetails) error {
	raw, _ := json.Marshal(b)
	return s.x.one(ctx, b.TenantID, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO billing_details (tenant_id, party_id, doc, updated_at) VALUES ($1,$2,$3,$4)
			ON CONFLICT (tenant_id, party_id) DO UPDATE SET doc=EXCLUDED.doc, updated_at=EXCLUDED.updated_at`, b.TenantID, b.PartyID, string(raw), b.UpdatedAt)
		return err
	})
}

func (s pgInvoicing) Billing(ctx context.Context, tenantID, partyID string) (out *model.BillingDetails, err error) {
	err = s.x.one(ctx, tenantID, func(tx *sql.Tx) error {
		out, err = docOne[model.BillingDetails](tx, ctx, `SELECT doc FROM billing_details WHERE tenant_id=$1 AND party_id=$2`, tenantID, partyID)
		return err
	})
	return out, err
}

func (s pgInvoicing) ListBilling(ctx context.Context, tenantID string) (out []model.BillingDetails, err error) {
	err = s.x.one(ctx, tenantID, func(tx *sql.Tx) error {
		out, err = docs[model.BillingDetails](tx.QueryContext(ctx, `SELECT doc FROM billing_details WHERE tenant_id=$1`, tenantID))
		return err
	})
	return out, err
}

func (s pgInvoicing) PutRef(ctx context.Context, r *model.InvoiceRef) error {
	raw, _ := json.Marshal(r)
	return s.x.one(ctx, r.TenantID, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO invoice_refs (tenant_id, doc_kind, doc_id, doc, updated_at) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (tenant_id, doc_kind, doc_id) DO UPDATE SET doc=EXCLUDED.doc, updated_at=EXCLUDED.updated_at`, r.TenantID, r.DocKind, r.DocID, string(raw), r.RecordedAt)
		return err
	})
}

func (s pgInvoicing) Refs(ctx context.Context, tenantID, docKind string) (out []model.InvoiceRef, err error) {
	err = s.x.one(ctx, tenantID, func(tx *sql.Tx) error {
		out, err = docs[model.InvoiceRef](tx.QueryContext(ctx, `SELECT doc FROM invoice_refs WHERE tenant_id=$1 AND ($2 = '' OR doc_kind=$2)`, tenantID, docKind))
		return err
	})
	return out, err
}
