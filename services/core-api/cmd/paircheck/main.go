// Command paircheck is a dev tool: it runs the REAL partnerbridge client
// against a live LiveryOS partner API (quote -> booking -> idempotent
// retry) and exits non-zero on any deviation. Used by LiveryOS's
// scripts/pair_test.sh for the live CE<->LiveryOS pair test; not part of
// the production deployment.
//
// Env:
//
//	PAIR_BASE_URL   https://... (the client refuses non-https)
//	PAIR_API_KEY    scoped partner key (X-Api-Key)
//	PAIR_CA_CERT    optional PEM file added to the root pool (local CA)
//	PAIR_MARKET     PT (default) or NG
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"concierge-engine/services/core-api/internal/partnerbridge"
)

func main() {
	base := os.Getenv("PAIR_BASE_URL")
	key := os.Getenv("PAIR_API_KEY")
	market := os.Getenv("PAIR_MARKET")
	if market == "" {
		market = "PT"
	}
	currency := partnerbridge.MarketCurrency[market]

	hc := &http.Client{}
	if caFile := os.Getenv("PAIR_CA_CERT"); caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			log.Fatalf("paircheck: read CA: %v", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			log.Fatalf("paircheck: CA file %s has no PEM certs", caFile)
		}
		hc.Transport = &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	}

	client, err := partnerbridge.NewClient(base, key, market, hc)
	if err != nil {
		log.Fatalf("paircheck: client: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	corr := fmt.Sprintf("paircheck-%d", time.Now().Unix())
	quote, err := client.RequestQuote(ctx, &partnerbridge.QuoteRequest{
		Pickup: "R. Augusta 120, Lisboa", Dropoff: "Aeroporto Humberto Delgado",
		PickupAt: time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339),
		Passengers: 2, ServiceType: "transport", Currency: currency,
		CorrelationID: corr,
	})
	if err != nil {
		log.Fatalf("paircheck: quote: %v", err)
	}
	fmt.Printf("QUOTE %s\n", mustJSON(quote))

	booking, err := client.CreateBooking(ctx, &partnerbridge.BookingRequest{
		QuoteID: quote.QuoteID, CorrelationID: corr, IdempotencyKey: corr,
	})
	if err != nil {
		log.Fatalf("paircheck: booking: %v", err)
	}
	fmt.Printf("BOOKING %s\n", mustJSON(booking))

	// retry with the SAME idempotency key: must replay, not duplicate
	replay, err := client.CreateBooking(ctx, &partnerbridge.BookingRequest{
		QuoteID: quote.QuoteID, CorrelationID: corr, IdempotencyKey: corr,
	})
	if err != nil {
		log.Fatalf("paircheck: booking retry: %v", err)
	}
	if replay.BookingID != booking.BookingID {
		log.Fatalf("paircheck: idempotent retry returned %s, want %s",
			replay.BookingID, booking.BookingID)
	}
	fmt.Printf("REPLAY_OK %s\n", replay.BookingID)
	fmt.Println("PAIRCHECK_OK")
}

func mustJSON(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		log.Fatalf("paircheck: marshal: %v", err)
	}
	return string(data)
}
