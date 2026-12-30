package server_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestMetaLeadWebhook(t *testing.T) {
	t.Setenv("META_APP_SECRET", "s3cret")
	t.Setenv("META_VERIFY_TOKEN", "vt")
	env := newEnv(t)
	res, _ := http.Get(env.server.URL + "/v1/hooks/meta/" + env.tenantID + "?hub.mode=subscribe&hub.verify_token=vt&hub.challenge=42")
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || string(b) != "42" {
		t.Fatalf("handshake: %d %s", res.StatusCode, b)
	}
	res, _ = http.Get(env.server.URL + "/v1/hooks/meta/" + env.tenantID + "?hub.mode=subscribe&hub.verify_token=no&hub.challenge=42")
	if res.StatusCode != 403 {
		t.Fatalf("wrong token: %d", res.StatusCode)
	}
	body, _ := json.Marshal(map[string]any{"object": "page", "entry": []any{map[string]any{"changes": []any{map[string]any{
		"field": "leadgen", "value": map[string]any{"leadgen_id": "L1", "form_id": "F1", "platform": "ig", "campaign_name": "Summer transfers",
			"field_data": []any{map[string]any{"name": "full_name", "values": []string{"Ana Lopes"}},
				map[string]any{"name": "email", "values": []string{"ana@example.com"}},
				map[string]any{"name": "travel_date", "values": []string{"2027-07-01"}}}}}}}}})
	post := func(sig string) (int, map[string]any) {
		req, _ := http.NewRequest("POST", env.server.URL+"/v1/hooks/meta/"+env.tenantID, bytes.NewReader(body))
		req.Header.Set("X-Hub-Signature-256", sig)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	if code, _ := post("sha256=00"); code != 401 {
		t.Fatalf("bad signature: %d", code)
	}
	mac := hmac.New(sha256.New, []byte("s3cret"))
	mac.Write(body)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	code, out := post(sig)
	if code != 200 || len(out["lead_ids"].([]any)) != 1 {
		t.Fatalf("lead: %d %+v", code, out)
	}
	post(sig) // Meta retries: the same lead is not added twice
	var list struct {
		Leads []map[string]any `json:"leads"`
	}
	env.do("GET", "/v1/leads", env.tenantID, nil, http.StatusOK, &list)
	if len(list.Leads) != 1 || list.Leads[0]["channel"] != "instagram" || list.Leads[0]["campaign"] != "Summer transfers" {
		t.Fatalf("leads: %+v", list.Leads)
	}
}
