//! Ledger port + HTTP surface. TigerBeetle is the production backend; the
//! interface is PSP/Mojaloop-agnostic (deferred-register: un-deferring
//! Mojaloop is an adapter project, not a ledger migration).

use axum::{extract::State, response::Json, routing::post, Router};
use serde::{Deserialize, Serialize};
use std::sync::Arc;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "SCREAMING_SNAKE_CASE")]
pub enum LedgerCode {
    ClientClearing,
    TenantRevenue,
    PlatformFees,
    PartnerPayable,
    DepositsLiability,
    InFlightSettlement,
    PartnerClearing, // outbound partner settlements (Phase 2 payouts)
    FxGainLoss,      // FX + scheme-fee differences on settlement (Phase 2)
}

impl LedgerCode {
    /// Stable account code per ledger (TigerBeetle account code namespace).
    pub fn code(self) -> u16 {
        match self {
            LedgerCode::ClientClearing => 1000,
            LedgerCode::TenantRevenue => 2000,
            LedgerCode::PlatformFees => 3000,
            LedgerCode::PartnerPayable => 4000,
            LedgerCode::DepositsLiability => 5000,
            LedgerCode::InFlightSettlement => 6000,
            LedgerCode::PartnerClearing => 6100,
            LedgerCode::FxGainLoss => 7000,
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Posting {
    pub debit_code: LedgerCode,
    pub credit_code: LedgerCode,
    pub amount_minor: i64,
    pub currency: String,
    pub tenant_id: String,
    #[serde(default)]
    pub booking_id: String,
    pub idempotency_key: String,
}

#[derive(Debug, Serialize)]
pub struct PostingResult {
    pub transfer_id: String,
    pub duplicate: bool,
}

/// Ledger port: double-entry, idempotent, deterministic.
#[axum::async_trait]
pub trait Ledger: Send + Sync {
    async fn post(&self, p: &Posting) -> Result<PostingResult, LedgerError>;
    /// Balance of (tenant, account code, currency) in minor units.
    async fn balance(
        &self,
        tenant_id: &str,
        code: LedgerCode,
        currency: &str,
    ) -> Result<i64, LedgerError>;
}

#[derive(Debug, thiserror::Error)]
pub enum LedgerError {
    #[error("invalid posting: {0}")]
    Invalid(String),
    #[error("ledger backend: {0}")]
    Backend(String),
}

pub fn router<L: Ledger + ?Sized + 'static>(ledger: Arc<L>) -> Router {
    Router::new()
        .route("/healthz", axum::routing::get(|| async { "ok" }))
        .route("/v1/postings", post(post_entry))
        .route("/v1/balances", post(balance))
        .with_state(ledger)
}

async fn post_entry<L: Ledger + ?Sized>(
    State(ledger): State<Arc<L>>,
    Json(p): Json<Posting>,
) -> Result<Json<PostingResult>, (axum::http::StatusCode, String)> {
    if p.amount_minor <= 0 {
        return Err((
            axum::http::StatusCode::UNPROCESSABLE_ENTITY,
            "amount must be positive".into(),
        ));
    }
    if p.debit_code == p.credit_code {
        return Err((
            axum::http::StatusCode::UNPROCESSABLE_ENTITY,
            "debit and credit must differ (double-entry)".into(),
        ));
    }
    ledger
        .post(&p)
        .await
        .map(Json)
        .map_err(|e| (axum::http::StatusCode::BAD_GATEWAY, e.to_string()))
}

#[derive(Debug, Deserialize)]
#[allow(dead_code)]
struct BalanceQuery {
    tenant_id: String,
    code: LedgerCode,
    currency: String,
}

async fn balance<L: Ledger + ?Sized>(
    State(ledger): State<Arc<L>>,
    Json(q): Json<BalanceQuery>,
) -> Result<Json<serde_json::Value>, (axum::http::StatusCode, String)> {
    ledger
        .balance(&q.tenant_id, q.code, &q.currency)
        .await
        .map(|b| Json(serde_json::json!({ "balance_minor": b })))
        .map_err(|e| (axum::http::StatusCode::BAD_GATEWAY, e.to_string()))
}

// ------------------------------------------------------------ tigerbeetle
// Production backend: the TigerBeetle wire protocol via the client crate
// pinned to the server image minor (0.16.40 — see Cargo.toml). The
// account-per-(tenant,code,currency) mapping is deterministic
// (sha256 -> u128), and idempotency keys map to TB transfer ids, so a
// retried posting converges on the SAME transfer and TigerBeetle reports
// `exists` — exactly-once by construction, never double-posted money.
use tigerbeetle_unofficial as tb;
use tigerbeetle_unofficial::error::{
    CreateAccountErrorKind, CreateAccountsError, CreateTransferErrorKind, CreateTransfersError,
};

/// One TigerBeetle ledger per currency. Cross-currency transfers are
/// impossible: a transfer's debit and credit accounts share the ledger
/// of its currency, and unknown currencies are refused here — they are
/// never converted, never blended.
pub fn ledger_id(currency: &str) -> Result<u32, LedgerError> {
    match currency {
        "EUR" => Ok(1),
        "NGN" => Ok(2),
        other => Err(LedgerError::Invalid(format!(
            "no ledger for currency {other:?} — currencies are never blended"
        ))),
    }
}

/// TigerBeetle forbids transfer ids 0 and u128::MAX (reserved sentinels).
fn checked_transfer_id(id_hex: &str) -> Result<u128, LedgerError> {
    let id = u128::from_str_radix(id_hex, 16)
        .map_err(|e| LedgerError::Invalid(format!("transfer id: {e}")))?;
    if id == 0 || id == u128::MAX {
        return Err(LedgerError::Invalid(
            "idempotency key hashes to a reserved TigerBeetle id".into(),
        ));
    }
    Ok(id)
}

pub struct TigerBeetleLedger {
    client: tb::Client,
    /// Mixed into every account and transfer id so several apps (or
    /// environments) can share one TigerBeetle cluster without id clashes.
    /// Empty = ids exactly as before.
    namespace: String,
}

/// Prefix `s` with the namespace, or return it unchanged when there is none.
pub fn namespaced(namespace: &str, s: &str) -> String {
    if namespace.is_empty() {
        s.to_string()
    } else {
        format!("{namespace}:{s}")
    }
}

impl TigerBeetleLedger {
    pub async fn connect(
        cluster: u128,
        addresses: &str,
        namespace: &str,
    ) -> Result<Self, LedgerError> {
        let client = tb::Client::new(cluster, addresses.as_bytes())
            .map_err(|e| LedgerError::Backend(format!("client init: {e}")))?;
        // Prove connectivity AT connect time — a lazy client that only
        // fails on the first posting is how silent ledger outages start.
        // Bounded by a timeout: an unreachable replica must fail fast,
        // never hang the process (tests and CI run without a cluster).
        let handshake = client.lookup_accounts(vec![1u128]);
        match tokio::time::timeout(std::time::Duration::from_secs(3), handshake).await {
            Ok(Ok(_)) => Ok(Self {
                client,
                namespace: namespace.to_string(),
            }),
            Ok(Err(e)) => Err(LedgerError::Backend(format!("handshake: {e}"))),
            Err(_) => Err(LedgerError::Backend(
                "handshake timed out after 3s — replica unreachable".into(),
            )),
        }
    }

    /// Idempotent account creation: `exists` is success, everything else
    /// is a backend error. Accounts are deterministic per
    /// (tenant, code, currency), so re-creating is a no-op.
    async fn ensure_account(
        &self,
        account_id: u128,
        code: LedgerCode,
        ledger: u32,
    ) -> Result<(), LedgerError> {
        let account = tb::Account::new(account_id, ledger, code.code());
        match self.client.create_accounts(vec![account]).await {
            Ok(()) => Ok(()),
            Err(CreateAccountsError::Api(api)) => {
                if api
                    .as_ref()
                    .iter()
                    .all(|e| matches!(e.kind(), CreateAccountErrorKind::Exists))
                {
                    Ok(())
                } else {
                    Err(LedgerError::Backend(format!("create account: {api}")))
                }
            }
            Err(e) => Err(LedgerError::Backend(format!("create account: {e}"))),
        }
    }
}

#[axum::async_trait]
impl Ledger for TigerBeetleLedger {
    async fn post(&self, p: &Posting) -> Result<PostingResult, LedgerError> {
        if p.amount_minor <= 0 {
            return Err(LedgerError::Invalid(
                "amount must be positive integer minor units".into(),
            ));
        }
        let ledger = ledger_id(&p.currency)?;
        let transfer_id = deterministic_id(&namespaced(&self.namespace, &p.idempotency_key));
        let id = checked_transfer_id(&transfer_id)?;
        let tenant = namespaced(&self.namespace, &p.tenant_id);
        let debit = account_id_u128(&tenant, p.debit_code, &p.currency);
        let credit = account_id_u128(&tenant, p.credit_code, &p.currency);
        self.ensure_account(debit, p.debit_code, ledger).await?;
        self.ensure_account(credit, p.credit_code, ledger).await?;
        let transfer = tb::Transfer::new(id)
            .with_debit_account_id(debit)
            .with_credit_account_id(credit)
            .with_amount(p.amount_minor as u128)
            .with_ledger(ledger)
            .with_code(1);
        match self.client.create_transfers(vec![transfer]).await {
            Ok(()) => Ok(PostingResult {
                transfer_id,
                duplicate: false,
            }),
            Err(CreateTransfersError::Api(api)) => {
                // `exists` = this idempotency key already posted — that is
                // the exactly-once contract, NOT a failure.
                if api
                    .as_ref()
                    .iter()
                    .all(|e| matches!(e.kind(), CreateTransferErrorKind::Exists))
                {
                    Ok(PostingResult {
                        transfer_id,
                        duplicate: true,
                    })
                } else {
                    Err(LedgerError::Backend(format!("create transfer: {api}")))
                }
            }
            Err(e) => Err(LedgerError::Backend(format!("create transfer: {e}"))),
        }
    }

    async fn balance(
        &self,
        tenant_id: &str,
        code: LedgerCode,
        currency: &str,
    ) -> Result<i64, LedgerError> {
        let account_id = account_id_u128(&namespaced(&self.namespace, tenant_id), code, currency);
        let accounts = self
            .client
            .lookup_accounts(vec![account_id])
            .await
            .map_err(|e| LedgerError::Backend(format!("lookup accounts: {e}")))?;
        // An account that has never been posted to has zero balance.
        let bal = accounts
            .first()
            .map(|a| a.debits_posted() as i64 - a.credits_posted() as i64)
            .unwrap_or(0);
        Ok(bal)
    }
}

/// Deterministic 128-bit id from an idempotency key (exactly-once semantics).
pub fn deterministic_id(key: &str) -> String {
    use sha2::{Digest, Sha256};
    let h = Sha256::digest(key.as_bytes());
    hex_encode(&h[..16])
}

fn hex_encode(b: &[u8]) -> String {
    let mut s = String::with_capacity(b.len() * 2);
    for byte in b {
        s.push_str(&format!("{:02x}", byte));
    }
    s
}

/// Deterministic u128 account ID for TigerBeetle.
/// Maps (tenant_id, LedgerCode, currency) -> sha256 -> first 16 bytes as u128.
/// This is the same deterministic contract used for transfer ids, ensuring
/// that retries and replays converge on the same account.
pub fn account_id_u128(tenant_id: &str, code: LedgerCode, currency: &str) -> u128 {
    use sha2::{Digest, Sha256};
    let composite = format!("{}:{}:{}", tenant_id, code.code(), currency);
    let h = Sha256::digest(composite.as_bytes());
    let mut bytes = [0u8; 16];
    bytes.copy_from_slice(&h[..16]);
    u128::from_be_bytes(bytes)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn account_id_is_deterministic() {
        let a = account_id_u128("taylor", LedgerCode::TenantRevenue, "EUR");
        let b = account_id_u128("taylor", LedgerCode::TenantRevenue, "EUR");
        assert_eq!(a, b, "account_id must be deterministic for the same input");
    }

    #[test]
    fn account_id_differs_by_tenant() {
        let a = account_id_u128("taylor", LedgerCode::TenantRevenue, "EUR");
        let b = account_id_u128("other", LedgerCode::TenantRevenue, "EUR");
        assert_ne!(a, b, "different tenants must map to different account ids");
    }

    #[test]
    fn account_id_differs_by_code() {
        let a = account_id_u128("taylor", LedgerCode::TenantRevenue, "EUR");
        let b = account_id_u128("taylor", LedgerCode::ClientClearing, "EUR");
        assert_ne!(a, b, "different codes must map to different account ids");
    }

    #[test]
    fn account_id_differs_by_currency() {
        let a = account_id_u128("taylor", LedgerCode::TenantRevenue, "EUR");
        let b = account_id_u128("taylor", LedgerCode::TenantRevenue, "USD");
        assert_ne!(
            a, b,
            "different currencies must map to different account ids"
        );
    }

    #[tokio::test]
    async fn tigerbeetle_balance_returns_zero_for_unposted_account() {
        // Integration-gated: needs a TigerBeetle replica at 127.0.0.1:3000
        // (compose service). Without one, the test skips — CI unit runs
        // must not pretend a cluster exists.
        let Ok(tb) = TigerBeetleLedger::connect(0, "127.0.0.1:3000", "").await else {
            eprintln!("skipping: no TigerBeetle replica at 127.0.0.1:3000");
            return;
        };
        let bal = tb
            .balance("taylor", LedgerCode::TenantRevenue, "EUR")
            .await
            .unwrap();
        assert_eq!(bal, 0, "unposted account must have zero balance");
    }

    #[tokio::test]
    async fn tigerbeetle_balance_is_deterministic() {
        let Ok(tb) = TigerBeetleLedger::connect(0, "127.0.0.1:3000", "").await else {
            eprintln!("skipping: no TigerBeetle replica at 127.0.0.1:3000");
            return;
        };
        let a = tb
            .balance("taylor", LedgerCode::TenantRevenue, "EUR")
            .await
            .unwrap();
        let b = tb
            .balance("taylor", LedgerCode::TenantRevenue, "EUR")
            .await
            .unwrap();
        assert_eq!(a, b, "balance query must be deterministic");
    }

    #[test]
    fn namespace_separates_ids_and_empty_keeps_them() {
        assert_eq!(namespaced("", "taylor"), "taylor");
        assert_eq!(namespaced("ce-dev", "taylor"), "ce-dev:taylor");
        let plain = account_id_u128("taylor", LedgerCode::TenantRevenue, "EUR");
        let spaced = account_id_u128(
            &namespaced("ce-dev", "taylor"),
            LedgerCode::TenantRevenue,
            "EUR",
        );
        assert_ne!(
            plain, spaced,
            "namespaced accounts must not collide with plain ones"
        );
        assert_ne!(
            deterministic_id("booking-42:capture"),
            deterministic_id(&namespaced("ce-dev", "booking-42:capture"))
        );
    }

    #[test]
    fn ledger_id_maps_supported_currencies_only() {
        assert_eq!(ledger_id("EUR").unwrap(), 1);
        assert_eq!(ledger_id("NGN").unwrap(), 2);
        assert!(ledger_id("USD").is_err(), "unknown currency is refused");
        assert!(ledger_id("eur").is_err(), "currency codes are exact");
    }

    #[test]
    fn transfer_id_parses_and_rejects_sentinels() {
        let id_hex = deterministic_id("booking-42:capture");
        assert!(checked_transfer_id(&id_hex).is_ok());
        assert!(checked_transfer_id(&"0".repeat(32)).is_err());
        assert!(checked_transfer_id(&"f".repeat(32)).is_err());
        assert!(checked_transfer_id("not-hex").is_err());
    }

    #[tokio::test]
    async fn tigerbeetle_post_is_exactly_once_on_retry() {
        // Integration-gated: proves the money contract against a real
        // replica — first post lands, retry with the SAME idempotency key
        // returns duplicate instead of double-posting.
        let Ok(tb) = TigerBeetleLedger::connect(0, "127.0.0.1:3000", "").await else {
            eprintln!("skipping: no TigerBeetle replica at 127.0.0.1:3000");
            return;
        };
        let nanos = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .unwrap()
            .as_nanos();
        let p = Posting {
            debit_code: LedgerCode::ClientClearing,
            credit_code: LedgerCode::TenantRevenue,
            amount_minor: 1000,
            currency: "EUR".into(),
            tenant_id: format!("t-it-{nanos}"),
            booking_id: "BK-IT".into(),
            idempotency_key: format!("it-post-{nanos}"),
        };
        let first = tb.post(&p).await.unwrap();
        assert!(!first.duplicate, "first post must not be a duplicate");
        let retry = tb.post(&p).await.unwrap();
        assert!(retry.duplicate, "retry must be reported as duplicate");
        assert_eq!(first.transfer_id, retry.transfer_id);
        let debit_bal = tb
            .balance(&p.tenant_id, LedgerCode::ClientClearing, "EUR")
            .await
            .unwrap();
        let credit_bal = tb
            .balance(&p.tenant_id, LedgerCode::TenantRevenue, "EUR")
            .await
            .unwrap();
        // Balance = debits_posted - credits_posted. Double-entry means the
        // two legs sum to ZERO: exactly one posting landed, never two.
        assert_eq!(debit_bal, 1000);
        assert_eq!(credit_bal, -1000);
        assert_eq!(debit_bal + credit_bal, 0, "double-entry must conserve");
    }

    #[tokio::test]
    async fn tigerbeetle_post_refuses_unknown_currency() {
        let Ok(tb) = TigerBeetleLedger::connect(0, "127.0.0.1:3000", "").await else {
            eprintln!("skipping: no TigerBeetle replica at 127.0.0.1:3000");
            return;
        };
        let p = Posting {
            debit_code: LedgerCode::ClientClearing,
            credit_code: LedgerCode::TenantRevenue,
            amount_minor: 100,
            currency: "USD".into(),
            tenant_id: "t-it".into(),
            booking_id: "BK-IT".into(),
            idempotency_key: "it-bad-currency".into(),
        };
        let err = tb.post(&p).await.unwrap_err();
        assert!(
            matches!(err, LedgerError::Invalid(_)),
            "unknown currency must be Invalid, got {err}"
        );
    }
}
