package ml

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientUnavailableWhenBaseEmpty(t *testing.T) {
	c := NewClient("")
	if c.Available() {
		t.Fatal("expected unavailable when base empty")
	}
	_, err := c.ScoreFraud(context.Background(), "t1", "e1", FraudRecord{}, false)
	if err != ErrMLUnavailable {
		t.Fatalf("expected ErrMLUnavailable, got %v", err)
	}
	_, err = c.ScoreDemand(context.Background(), "t1", "e1", DemandRecord{}, false)
	if err != ErrMLUnavailable {
		t.Fatalf("expected ErrMLUnavailable, got %v", err)
	}
}

func TestClientScoreFraudRoundtrip(t *testing.T) {
	 srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ml/score/fraud" {
			http.NotFound(w, r)
			return
		}
		var p fraudPayload
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if len(p.Records) != 1 {
			http.Error(w, "expected 1 record", http.StatusBadRequest)
			return
		}
		resp := fraudAPIResponse{
			Predictions:    []float64{0.85},
			ModelVersion:   "fraud-v3",
			DataProvenance: "synth",
			Shadow:         p.Shadow,
		}
		if p.Shadow {
			resp.ShadowScores = []float64{0.82}
			resp.ShadowVersion = "fraud-v4"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := NewClient(srv.URL)
	resp, err := c.ScoreFraud(context.Background(), "t1", "e1", FraudRecord{AmountMinor: 1000, Currency: "EUR"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Score != 0.85 {
		t.Fatalf("score: want 0.85, got %f", resp.Score)
	}
	if resp.ModelVersion != "fraud-v3" {
		t.Fatalf("model_version: want fraud-v3, got %s", resp.ModelVersion)
	}
	if resp.Shadow {
		t.Fatal("expected shadow=false")
	}

	// Shadow request
	resp2, err := c.ScoreFraud(context.Background(), "t1", "e1", FraudRecord{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !resp2.Shadow {
		t.Fatal("expected shadow=true")
	}
	if resp2.ShadowScore != 0.82 {
		t.Fatalf("shadow_score: want 0.82, got %f", resp2.ShadowScore)
	}
}

func TestClientScoreDemandRoundtrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ml/score/demand" {
			http.NotFound(w, r)
			return
		}
		resp := demandAPIResponse{
			Predictions:    []float64{1.35},
			ModelVersion:   "demand-v2",
			DataProvenance: "synth",
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := NewClient(srv.URL)
	resp, err := c.ScoreDemand(context.Background(), "t1", "e1", DemandRecord{ZoneID: "z1", Hour: 14}, false)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Score != 1.35 {
		t.Fatalf("score: want 1.35, got %f", resp.Score)
	}
}

func TestClientFailOpenOnTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, WithTimeout(50*time.Millisecond))
	_, err := c.ScoreFraud(context.Background(), "t1", "e1", FraudRecord{}, false)
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if err != ErrMLUnavailable {
		t.Logf("timeout wrapped as unavailable: %v", err)
	}
}

func TestClientFailOpenOn503(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "no production model"})
	}))
	defer srv.Close()

	c := NewClient(srv.URL)
	_, err := c.ScoreFraud(context.Background(), "t1", "e1", FraudRecord{}, false)
	if err != ErrMLUnavailable {
		t.Fatalf("expected ErrMLUnavailable on 503, got %v", err)
	}
}
