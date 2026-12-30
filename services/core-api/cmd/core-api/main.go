// Command core-api runs the Concierge Engine modular monolith:
// tenancy, catalog, booking & quote engine, dispatch, payments and the
// unified conversation inbox — one binary, well-bounded modules
// (Master Spec §9: modular monolith first, extraction path open).
package main

import (
	"concierge-engine/services/core-api/internal/kcadmin"
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"concierge-engine/services/core-api/internal/blobstore"
	"concierge-engine/services/core-api/internal/config"
	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/oidc"
	"concierge-engine/services/core-api/internal/partnerbridge"
	"concierge-engine/services/core-api/internal/server"
	"concierge-engine/services/core-api/internal/store"
	"concierge-engine/services/core-api/internal/tenantctx"
)

func main() {
	cfg := config.Load()

	// Default: in-memory stores (fast local dev, tests, demos).
	// CE_STORE=pg selects the Postgres implementation (db/migrations).
	var st store.Store
	switch cfg.StoreKind {
	case "pg":
		pg, err := store.NewPostgres(cfg.DatabaseURL)
		if err != nil {
			log.Fatalf("postgres: %v", err)
		}
		st = pg
		log.Println("store: postgres (RLS enforced)")
	default:
		st = store.NewMemory()
		log.Println("store: in-memory")
	}
	// Phase 49: Apache OpenDAL media storage. When CE_BLOB_ADAPTER_URL is
	// set, media bytes route through the blob-adapter (OpenDAL: fs/s3/gcs/
	// azblob/...) and rows keep metadata + storage_key; legacy inline rows
	// keep serving and POST /v1/media/backfill migrates them.
	storageEngine := "memory"
	if cfg.StoreKind == "pg" {
		storageEngine = "postgres-bytea"
	}
	// The unwrapped store keeps DB(): the LiveryOS seam stores need the
	// Postgres handle, and the blob-media wrapper below hides it (which
	// silently put the seam in memory — every restart forgot farm-ins).
	baseStore := st
	if cfg.BlobAdapterURL != "" {
		st = store.WithBlobMedia(st, blobstore.New(cfg.BlobAdapterURL))
		storageEngine = "opendal"
		log.Println("media storage: apache-opendal via blob-adapter", cfg.BlobAdapterURL)
	}
	defer st.Close()

	if cfg.WebhookRotationWindowHours > 0 {
		domain.WebhookRotationWindow = time.Duration(cfg.WebhookRotationWindowHours) * time.Hour
	}
	svc := domain.NewServices(st, domain.Deps{
		PolicyURL:            cfg.PolicyEngineURL,
		LedgerURL:            cfg.LedgerAdapterURL,
		MojaloopURL:          cfg.MojaloopURL,
		AvinodeURL:           cfg.AvinodeURL,
		AvinodeKey:           cfg.AvinodeKey,
		FieldKeyB64:          cfg.FieldKeyB64,
		TripSecret:           cfg.TripSecret,
		PublicBase:           cfg.PublicBase,
		StripeKey:            cfg.StripeKey,
		StripeBase:           cfg.StripeBase,
		StripeWHSec:          cfg.StripeWHSec,
		PaystackKey:          cfg.PaystackKey,
		PaystackBase:         cfg.PaystackBase,
		AmadeusBase:          cfg.AmadeusBase,
		AmadeusID:            cfg.AmadeusID,
		AmadeusSecret:        cfg.AmadeusSecret,
		AgentURL:             cfg.AgentURL,
		WhatsAppURL:          cfg.WhatsAppURL,
		EmailURL:             cfg.EmailURL,
		OperatorPhone:        cfg.OperatorPhone,
		GeocodeURL:           cfg.GeocodeURL,
		GeocodeKey:           cfg.GeocodeKey,
		ConsoleBase:          cfg.ConsoleBase,
		Registrar:            registrar(cfg),
		MusicProvider:        cfg.MusicProvider,
		MusicURL:             cfg.MusicURL,
		MusicKey:             cfg.MusicKey,
		PayoutCallbackSecret: cfg.PayoutCallbackSecret,
		StorageEngine:        storageEngine,
		OpenSearchURL:        cfg.OpenSearchURL,
		OpenSearchIndex:      cfg.OpenSearchIndex,
		SMSURL:               cfg.SMSURL,
		PushURL:              cfg.PushURL,
		MLURL:                cfg.MLURL,
		ETABase:              cfg.ETABase,
		Now:                  time.Now,
	})
	if cfg.FieldKeyB64 == "" {
		log.Println("WARNING: CE_FIELD_KEY not set — VIP field-level encryption disabled (dev only)")
	}
	if cfg.TripSecret == "" {
		log.Println("WARNING: CE_TRIP_SECRET not set — using dev chauffeur-link secret")
	}
	if cfg.StripeKey == "" {
		log.Println("WARNING: CE_STRIPE_KEY not set — payment links use the deterministic sandbox URL")
	}
	if cfg.StripeKey != "" && cfg.StripeWHSec == "" {
		log.Println("WARNING: CE_STRIPE_WEBHOOK_SECRET not set — Stripe webhooks will all be rejected")
	}
	if cfg.AmadeusID == "" {
		log.Println("GDS: no Amadeus credentials — deterministic mock supply (dev/CI)")
	}
	if svc.Search == nil {
		log.Println("search: CE_OPENSEARCH_URL unset — routes answer 503 (seam unwired)")
	} else {
		log.Println("search: OpenSearch wired")
	}
	if cfg.SMSURL == "" {
		log.Println("SMS: CE_SMS_ADAPTER_URL unset — SMS sends record failed honestly")
	}
	if cfg.PushURL == "" {
		log.Println("push: CE_PUSH_ADAPTER_URL unset — push sends record failed honestly")
	}
	if cfg.MLURL == "" {
		log.Println("ml: CE_ML_URL unset — fraud gate and demand hints fail-open with audit provenance")
	} else {
		log.Println("ml: scoring service wired at", cfg.MLURL)
	}

	// Phase 3: background webhook dispatcher (at-least-once delivery,
	// exponential backoff). Runs in-process; the outbox stays the durable spine.
	dispatchCtx, stopDispatch := context.WithCancel(context.Background())
	defer stopDispatch()
	// One replica per sweep at a time (see sweeplock.go).
	var sweeps sweepLock
	if pgDB, ok := baseStore.(interface{ DB() *sql.DB }); ok {
		sweeps.db = pgDB.DB()
	}
	go svc.Webhooks.RunDispatcher(dispatchCtx, 15*time.Second)

	// Phase 4: background case-SLA sweeper — every minute, escalate overdue
	// open cases per tenant (Taylor's SLA promise is operational, not manual).
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-dispatchCtx.Done():
				return
			case <-ticker.C:
				sweeps.run(dispatchCtx, "case-sla", func() {
					tenants, err := svc.Tenants.List(dispatchCtx)
					if err != nil {
						return
					}
					for _, t := range tenants {
						if n, err := svc.Cases.ScanSLA(dispatchCtx, t.ID); err == nil && n > 0 {
							log.Printf("case SLA sweep: tenant %s — %d escalated", t.Slug, n)
						}
					}
				})
			}
		}
	}()

	// Ledger replay (15 Dec 2026): every minute, re-send postings that never
	// reached TigerBeetle (adapter or cluster blip) with their original
	// idempotency keys; alert on any stuck for 10+ minutes.
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-dispatchCtx.Done():
				return
			case <-ticker.C:
				sweeps.run(dispatchCtx, "ledger-replay", func() {
					tenants, err := svc.Tenants.List(dispatchCtx)
					if err != nil {
						return
					}
					for _, t := range tenants {
						posted, stuck, err := svc.Payments.ReplayUnposted(dispatchCtx, t.ID, 200)
						switch {
						case err != nil:
							log.Printf("ledger replay: tenant %s — %v", t.Slug, err)
						case posted > 0 || stuck > 0:
							log.Printf("ledger replay: tenant %s — %d posted to TigerBeetle, %d still stuck", t.Slug, posted, stuck)
						}
					}
				})
			}
		}
	}()

	// Ride soundscape upkeep (2026-12-15): every minute per tenant, retry renders a restart cut off and remove audio
	// after the ride. Its own loop: a retry can take as long as a render, and must not hold up the ledger replay.
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-dispatchCtx.Done():
				return
			case <-ticker.C:
				sweeps.run(dispatchCtx, "soundscape-upkeep", func() {
					tenants, err := svc.Tenants.List(dispatchCtx)
					if err != nil {
						return
					}
					for _, t := range tenants {
						res, err := svc.Music.Upkeep(dispatchCtx, t.ID)
						switch {
						case err != nil:
							log.Printf("soundscape upkeep: tenant %s — %v", t.Slug, err)
						case res.Retried+res.Interrupted+res.Expired+res.Recovered > 0:
							log.Printf("soundscape upkeep: tenant %s — %d retried, %d interrupted, %d missed renders recovered, %d audio removed after the ride",
								t.Slug, res.Retried, res.Interrupted, res.Recovered, res.Expired)
						}
					}
				})
			}
		}
	}()

	// DDPortugal guest e-mails (2026-12-21): every minute per business, the chauffeur's details go to the guest
	// the business's set time before pickup (24 h by default), and again if the chauffeur changes.
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-dispatchCtx.Done():
				return
			case <-ticker.C:
				sweeps.run(dispatchCtx, "chauffeur-notices", func() {
					tenants, err := svc.Tenants.List(dispatchCtx)
					if err != nil {
						return
					}
					for _, t := range tenants {
						if n, err := svc.Notices.SweepChauffeur(dispatchCtx, t.ID); err != nil {
							log.Printf("chauffeur notices: tenant %s — %v", t.Slug, err)
						} else if n > 0 {
							log.Printf("chauffeur notices: tenant %s — %d sent", t.Slug, n)
						}
					}
				})
			}
		}
	}()

	// Phase 25: background lifecycle sweeper — hourly per tenant, sends
	// post-trip follow-ups and consent-gated win-backs through the outreach
	// engine. Idempotency keys make hourly re-runs safe; the config's
	// Disabled flag or per-tenant cadence decide what fires.
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-dispatchCtx.Done():
				return
			case <-ticker.C:
				sweeps.run(dispatchCtx, "lifecycle", func() {
					tenants, err := svc.Tenants.List(dispatchCtx)
					if err != nil {
						return
					}
					for _, t := range tenants {
						res, err := svc.FollowUps.Run(dispatchCtx, t.ID)
						if err != nil {
							log.Printf("lifecycle sweep: tenant %s — %v", t.Slug, err)
							continue
						}
						if res.PostTripSent+res.WinBackSent+res.WinBackHeld > 0 {
							log.Printf("lifecycle sweep: tenant %s — %d post-trip, %d win-back sent, %d held",
								t.Slug, res.PostTripSent, res.WinBackSent, res.WinBackHeld)
						}
						// Phase 35: deliver due scheduled sends (quiet-hours
						// deferrals, send-time optimization, drip steps).
						if n, err := svc.Outreach.RunDue(dispatchCtx, t.ID); err == nil && n > 0 {
							log.Printf("scheduled-send sweep: tenant %s — %d due", t.Slug, n)
						}
						// Phase 35 (O3): advance drip sequences — per-client
						// progress derived from the sends ledger.
						if res, err := svc.Sequences.Run(dispatchCtx, t.ID); err == nil && res.Sent+res.Held > 0 {
							log.Printf("sequence sweep: tenant %s — %d sent, %d held", t.Slug, res.Sent, res.Held)
						}
						// Phase 36: speed-to-lead SLA — page the operator roster
						// for NEW leads past the response window (once per lead).
						if n, err := svc.Leads.SweepSLA(dispatchCtx, t.ID); err == nil && n > 0 {
							log.Printf("lead SLA sweep: tenant %s — %d alerted", t.Slug, n)
						}
						// Phase 26: weekly acquisition pacing alert (Mondays
						// 09:00 UTC inside this hourly sweep — fires once).
						svc.Acquisition.PacingAlertIfDue(dispatchCtx, t.ID)
						// Phase 46: retention sweep — purge aged geo stamps,
						// scrub aged closed-conversation message bodies, purge
						// aged attribution events per the tenant's config.
						if res, err := svc.Retention.Run(dispatchCtx, t.ID); err != nil {
							log.Printf("retention sweep: tenant %s — %v", t.Slug, err)
						} else if res.GeoStampsPurged+res.MessageBodiesScrubbed+res.AttributionPurged > 0 {
							log.Printf("retention sweep: tenant %s — %d geo, %d bodies, %d attribution",
								t.Slug, res.GeoStampsPurged, res.MessageBodiesScrubbed, res.AttributionPurged)
						}
						// Phase 47: expire stale undecided KYC cases (document
						// freshness — a case never finished must not be
						// decidible forever).
						if n, err := svc.Kyc.ExpireStale(dispatchCtx, t.ID); err != nil {
							log.Printf("kyc expiry sweep: tenant %s — %v", t.Slug, err)
						} else if n > 0 {
							log.Printf("kyc expiry sweep: tenant %s — %d cases expired", t.Slug, n)
						}
						// Phase 48: settlement-timeout recovery — adapter
						// callbacks are fire-and-forget, so the core recovers
						// stale IN_FLIGHT payouts and batches on its own.
						if n, err := svc.Payouts.SweepTimeouts(dispatchCtx, t.ID); err != nil {
							log.Printf("payout timeout sweep: tenant %s — %v", t.Slug, err)
						} else if n > 0 {
							log.Printf("payout timeout sweep: tenant %s — %d compensated", t.Slug, n)
						}
						if n, err := svc.Settlements.SweepBatchTimeouts(dispatchCtx, t.ID); err != nil {
							log.Printf("batch timeout sweep: tenant %s — %v", t.Slug, err)
						} else if n > 0 {
							log.Printf("batch timeout sweep: tenant %s — %d compensated", t.Slug, n)
						}
						// Phase 67: folio dunning — escalating payment reminders
						// on issued bill-to-desk statements. The reminders ledger
						// on each folio is the evidence; one rung per sweep.
						if res, err := svc.Folios.RunDunning(dispatchCtx, t.ID); err != nil {
							log.Printf("folio dunning sweep: tenant %s — %v", t.Slug, err)
						} else if res.Sent+res.Skipped > 0 {
							log.Printf("folio dunning sweep: tenant %s — %d sent, %d skipped",
								t.Slug, res.Sent, res.Skipped)
						}
					}
				})
			}
		}
	}()

	// Phase 50: edge security — security headers on every response, tiered
	// rate limiting (per-IP anonymous / per-tenant), env-tunable.
	var srvOpts []server.Option
	if cfg.RateLimitOff {
		srvOpts = append(srvOpts, server.WithRateLimitDisabled())
	} else {
		srvOpts = append(srvOpts, server.WithRateLimits(
			cfg.RatePublicRPS, cfg.RatePublicBurst, cfg.RateTenantRPS, cfg.RateTenantBurst))
	}

	tenantctx.SetGatewayHeader(cfg.GatewayHeader)

	// Keycloak OIDC bearer auth: configured via CE_KEYCLOAK_ISSUER.
	if cfg.KeycloakIssuer != "" {
		oidcVerifier := oidc.NewVerifier(oidc.Config{
			IssuerURL:  cfg.KeycloakIssuer,
			Audience:   cfg.KeycloakAudience,
			JWKSURL:    cfg.KeycloakJWKSURL,
			CacheTTL:   time.Duration(cfg.KeycloakJWKSTTLMin) * time.Minute,
			HTTPClient: http.DefaultClient,
		})
		stopRefresh := oidcVerifier.StartBackgroundRefresh(dispatchCtx)
		defer stopRefresh()
		srvOpts = append(srvOpts, server.WithOIDCVerifier(oidcVerifier))
	}

	// Phase AD/AE/AG/75: the LiveryOS seam. ONE projection store is shared
	// by the webhook projector (writes) and the farm-in service (reads
	// live status) — status must come from verified events, not wishes.
	// With CE_STORE=pg all three seam stores are Postgres-backed
	// (restart-safe); memory stays for dev/tests.
	var projStore partnerbridge.ProjectionStore = partnerbridge.NewMapProjectionStore()
	var seenStore partnerbridge.SeenStore = partnerbridge.NewMapSeenStore()
	var farmRecordStore domain.FarmInRecordStore
	if pgDB, ok := baseStore.(interface{ DB() *sql.DB }); ok {
		var err error
		if projStore, err = partnerbridge.NewPostgresProjectionStore(pgDB.DB()); err != nil {
			log.Fatalf("liveryos pg projection store: %v", err)
		}
		if seenStore, err = partnerbridge.NewPostgresSeenStore(pgDB.DB()); err != nil {
			log.Fatalf("liveryos pg seen store: %v", err)
		}
		if farmRecordStore, err = domain.NewPgFarmInRecordStore(pgDB.DB()); err != nil {
			log.Fatalf("liveryos pg farm-in records: %v", err)
		}
		log.Println("liveryos seam stores: postgres (restart-safe)")
	}
	// Create projector early so the poller can share it (Gap 5).
	projector, projErr := partnerbridge.NewProjector(projStore)
	if projErr != nil {
		log.Fatalf("liveryos farm-in projector: %v", projErr)
	}

	// Phase AD/AE: event subscription. Only wired when the shared webhook
	// secret is configured — otherwise the route is absent (fail closed
	// by omission, never an unverified event stream). The seen store is
	// in-memory: a restart replays in-flight deliveries, and the
	// projector folds same-fact replays as no-ops, so dedupe durability
	// is not safety-critical (a Postgres seen store can replace it
	// without changing the contract).
	if cfg.LiveryOSWebhookSecret != "" {
		receiver, err := partnerbridge.NewReceiver(
			cfg.LiveryOSWebhookSecret, seenStore)
		if err != nil {
			log.Fatalf("liveryos webhook receiver: %v", err)
		}
		// Phase BF reverse seam: incidents -> triaged CE cases, fleet
		// applications -> partner vetting leads. Both idempotent on the
		// LiveryOS event id (deterministic per case/application).
		// LiveryOS labels events with its own tenant ("lagos_vip"), never
		// a CE business id: a farmed-in booking names its business through
		// CE's farm-in record; anything else goes by CE_LIVERYOS_TENANT_MAP.
		// Unresolvable events are refused (LiveryOS dead-letters them)
		// rather than opened in a business that does not exist.
		ceBusiness := func(label, bookingID string) (string, error) {
			if bookingID != "" && svc.FarmIn != nil {
				if id, ok := svc.FarmIn.TenantForBooking(bookingID); ok {
					return id, nil
				}
			}
			if id, ok := cfg.LiveryOSTenantMap[label]; ok {
				return id, nil
			}
			if id, ok := svc.LiveryOS.BusinessForFleet(context.Background(), label); ok {
				return id, nil
			}
			return "", fmt.Errorf("no CE business for liveryos tenant %q (booking %q) — set CE_LIVERYOS_TENANT_MAP", label, bookingID)
		}
		incidentHook := func(ctx context.Context, label string, pl partnerbridge.IncidentPayload, eventID string) error {
			tenantID, err := ceBusiness(label, pl.BookingID)
			if err != nil {
				return err
			}
			title := fmt.Sprintf("LiveryOS incident %s (%s)", pl.CaseID, pl.Status)
			text := fmt.Sprintf("%s\n\nprovenance: liveryos_webhook incident.reported ride=%s booking=%s reporter=%s",
				pl.Description, pl.Ride, pl.BookingID, pl.Reporter)
			_, err = svc.Cases.Open(ctx, tenantID, "", title, text, "liveryos:"+eventID)
			return err
		}
		leadHook := func(ctx context.Context, label string, pl partnerbridge.PartnerLeadPayload, eventID string) error {
			tenantID, err := ceBusiness(label, "")
			if err != nil {
				return err
			}
			notes := fmt.Sprintf("market=%s fleet_size=%d application=%s\n%s",
				pl.Market, pl.FleetSize, pl.ApplicationID, pl.Notes)
			_, err = svc.Leads.Capture(ctx, tenantID, domain.CaptureLeadInput{
				Kind: "partner", Name: pl.ContactName, Phone: pl.Phone,
				Email: pl.Email, Company: pl.FleetName,
				Source: "liveryos", Notes: notes,
				IdempotencyKey: "liveryos:" + eventID,
			})
			return err
		}
		webhookHandler, err := partnerbridge.NewWebhookHandler(receiver, projector,
			partnerbridge.WithIncidentHook(incidentHook),
			partnerbridge.WithPartnerLeadHook(leadHook))
		if err != nil {
			log.Fatalf("liveryos webhook handler: %v", err)
		}
		srvOpts = append(srvOpts, server.WithLiveryOSWebhook(webhookHandler))
		log.Println("liveryos webhook: POST /webhooks/liveryos wired (HMAC-verified, farm-in projection live)")
	} else {
		log.Println("liveryos webhook: CE_LIVERYOS_WEBHOOK_SECRET unset — route absent (seam unwired)")
	}

	// Phase AG: demand-side farm-in. All of URL/key/market or none.
	if cfg.LiveryOSPartnerURL != "" {
		var farmHTTP *http.Client
		if cfg.LiveryOSPartnerCA != "" {
			// private-CA deployment (staging, the pair test): extend the
			// system pool with the operator's PEM.
			pem, err := os.ReadFile(cfg.LiveryOSPartnerCA)
			if err != nil {
				log.Fatalf("liveryos farm-in CA: %v", err)
			}
			pool, err := x509.SystemCertPool()
			if err != nil || pool == nil {
				pool = x509.NewCertPool()
			}
			if !pool.AppendCertsFromPEM(pem) {
				log.Fatalf("liveryos farm-in CA: %s has no PEM certs", cfg.LiveryOSPartnerCA)
			}
			farmHTTP = &http.Client{Transport: &http.Transport{
				TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
		}
		bridgeClient, err := partnerbridge.NewClient(
			cfg.LiveryOSPartnerURL, cfg.LiveryOSPartnerKey, cfg.LiveryOSMarket, farmHTTP)
		if err != nil {
			log.Fatalf("liveryos farm-in client: %v", err)
		}
		farmIn, err := domain.NewFarmInService(bridgeClient, cfg.LiveryOSMarket,
			projStore, farmRecordStores(farmRecordStore)...)
		if err != nil {
			log.Fatalf("liveryos farm-in service: %v", err)
		}
		tenantKeys := map[string]string{}
		for biz, link := range cfg.LiveryOSBusinessLinks {
			c, err := partnerbridge.NewClient(cfg.LiveryOSPartnerURL, link.Key, link.Market, farmHTTP)
			if err != nil {
				log.Fatalf("liveryos farm-in link for %s: %v", biz, err)
			}
			if err := farmIn.AddBusinessLink(biz, c, link.Market); err != nil {
				log.Fatalf("liveryos farm-in link for %s: %v", biz, err)
			}
			tenantKeys[biz] = link.Key
			log.Printf("liveryos farm-in: business %s uses its own link, market %s", biz, link.Market)
		}
		svc.FarmIn = farmIn
		// 2026-12-30: every approved business gets its own LiveryOS fleet + key (see domain/liveryos_links.go).
		var linker *domain.LiveryOSLinker
		if cfg.LiveryOSProvisionSecret != "" {
			prov, perr := partnerbridge.NewProvisioner(cfg.LiveryOSPartnerURL, cfg.LiveryOSProvisionSecret, farmHTTP)
			if perr == nil {
				linker, perr = domain.NewLiveryOSLinker(svc, prov, cfg.TripSecret, func(biz, key, market string) error {
					c, err := partnerbridge.NewClient(cfg.LiveryOSPartnerURL, key, market, farmHTTP)
					if err != nil {
						return err
					}
					return farmIn.AddBusinessLink(biz, c, market)
				})
			}
			if perr != nil {
				log.Printf("liveryos fleets: not set up: %v", perr)
			} else {
				svc.LiveryOS = linker
				n, errs := linker.LoadAll(context.Background())
				for _, e := range errs {
					log.Printf("liveryos fleets: %v", e)
				}
				log.Printf("liveryos fleets: approving a business sets up its own fleet; %d connected businesses loaded", n)
			}
		} else {
			log.Println("liveryos fleets: CE_LIVERYOS_PROVISION_SECRET unset — businesses are not connected automatically")
		}
		log.Printf("liveryos farm-in: %s market %s (POST /v1/requests/{id}/farm-in live)",
			cfg.LiveryOSPartnerURL, cfg.LiveryOSMarket)
		// Gap 5: farm-in status poller.
		if projector != nil {
			poller, err := domain.NewFarmInPoller(cfg.LiveryOSPartnerURL, cfg.LiveryOSPartnerKey, projector, farmRecordStore, farmHTTP, time.Now)
			if err != nil {
				log.Printf("liveryos farm-in poller: %v", err)
			} else if !poller.IsDisabled() {
				go poller.WithTenantKeys(tenantKeys).WithKeyLookup(linker.KeyFor).Run(dispatchCtx)
				log.Println("liveryos farm-in poller: started")
			} else {
				log.Println("liveryos farm-in poller: disabled (endpoint unconfigured)")
			}
		}
	} else {
		log.Println("liveryos farm-in: CE_LIVERYOS_PARTNER_URL unset — routes answer 503 (seam unwired)")
	}

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           server.New(svc, srvOpts...),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("core-api listening on %s", cfg.ListenAddr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

// farmRecordStores normalizes the optional durable record store into the
// variadic NewFarmInService param (nil -> in-memory).
func farmRecordStores(st domain.FarmInRecordStore) []domain.FarmInRecordStore {
	if st == nil {
		return nil
	}
	return []domain.FarmInRecordStore{st}
}

// registrar: the Keycloak service account that creates business-owner logins; nil when not set up.
func registrar(cfg config.Config) *kcadmin.Client {
	if cfg.KCAdminURL == "" || cfg.KCRegistrarSecret == "" || cfg.KeycloakIssuer == "" {
		log.Println("business registration: CE_KC_ADMIN_URL / CE_KC_REGISTRAR_SECRET unset — owner logins cannot be created")
		return nil
	}
	realm := cfg.KeycloakIssuer[strings.LastIndex(cfg.KeycloakIssuer, "/")+1:]
	return &kcadmin.Client{BaseURL: cfg.KCAdminURL, Realm: realm, ClientID: cfg.KCRegistrarID, Secret: cfg.KCRegistrarSecret,
		ConsoleClientID: "concierge-console", RedirectURI: strings.TrimSuffix(cfg.ConsoleBase, "/") + "/"}
}
