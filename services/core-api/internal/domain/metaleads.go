package domain

// DDPortugal CHN-02 (2026-12-30): leads from Meta (Facebook / Instagram) lead-ad forms.
// Meta calls the webhook with a lead id; the form answers come either inside the call (field_data, as the
// simulator and some relays send it) or from Meta's Graph API with the page token. Each lead lands in the
// normal lead list with channel "meta" and the campaign, so the funnel report and the acquisition rule see it.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type MetaLeadValue struct {
	LeadgenID    string          `json:"leadgen_id"`
	FormID       string          `json:"form_id"`
	AdID         string          `json:"ad_id"`
	PageID       string          `json:"page_id"`
	CampaignName string          `json:"campaign_name,omitempty"`
	AdName       string          `json:"ad_name,omitempty"`
	Platform     string          `json:"platform,omitempty"` // fb | ig
	FieldData    []MetaFieldData `json:"field_data,omitempty"`
}

type MetaFieldData struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

type MetaWebhook struct {
	Object string `json:"object"`
	Entry  []struct {
		Changes []struct {
			Field string        `json:"field"`
			Value MetaLeadValue `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

type MetaLeadResult struct {
	Received int      `json:"received"`
	Created  []string `json:"lead_ids"`
	Skipped  []string `json:"skipped,omitempty"`
}

var metaHTTP = &http.Client{Timeout: 10 * time.Second}

// metaFetch asks Meta for the form answers when they did not come with the call.
func metaFetch(ctx context.Context, v *MetaLeadValue) error {
	token := os.Getenv("META_PAGE_TOKEN")
	if token == "" {
		return fmt.Errorf("the form answers were not sent and no Meta page token is set")
	}
	base := os.Getenv("META_GRAPH_URL")
	if base == "" {
		base = "https://graph.facebook.com/v21.0"
	}
	u := base + "/" + url.PathEscape(v.LeadgenID) + "?fields=field_data,campaign_name,ad_name,platform&access_token=" + url.QueryEscape(token)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	res, err := metaHTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("Meta answered %d", res.StatusCode)
	}
	var got MetaLeadValue
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		return err
	}
	v.FieldData, v.CampaignName, v.AdName, v.Platform = got.FieldData, got.CampaignName, got.AdName, got.Platform
	return nil
}

func metaField(fd []MetaFieldData, names ...string) string {
	for _, n := range names {
		for _, f := range fd {
			if strings.EqualFold(f.Name, n) && len(f.Values) > 0 {
				return strings.TrimSpace(f.Values[0])
			}
		}
	}
	return ""
}

func (svc *LeadService) FromMeta(ctx context.Context, tenantID string, hook MetaWebhook) (*MetaLeadResult, error) {
	out := &MetaLeadResult{Created: []string{}}
	for _, e := range hook.Entry {
		for _, c := range e.Changes {
			if c.Field != "leadgen" || c.Value.LeadgenID == "" {
				continue
			}
			out.Received++
			v := c.Value
			if len(v.FieldData) == 0 {
				if err := metaFetch(ctx, &v); err != nil {
					out.Skipped = append(out.Skipped, v.LeadgenID+": "+err.Error())
					continue
				}
			}
			name := metaField(v.FieldData, "full_name", "name")
			if name == "" {
				name = strings.TrimSpace(metaField(v.FieldData, "first_name") + " " + metaField(v.FieldData, "last_name"))
			}
			channel := "facebook"
			if v.Platform == "ig" {
				channel = "instagram"
			}
			campaign := v.CampaignName
			if campaign == "" {
				campaign = v.AdName
			}
			notes := []string{"Meta lead form " + v.FormID}
			for _, f := range v.FieldData {
				switch strings.ToLower(f.Name) {
				case "full_name", "name", "first_name", "last_name", "email", "phone_number", "phone", "company_name":
				default:
					notes = append(notes, f.Name+": "+strings.Join(f.Values, ", "))
				}
			}
			res, err := svc.Capture(ctx, tenantID, CaptureLeadInput{
				Kind: "person", Name: name, Email: metaField(v.FieldData, "email"),
				Phone: metaField(v.FieldData, "phone_number", "phone"), Company: metaField(v.FieldData, "company_name"),
				Notes: strings.Join(notes, "\n"), Source: "meta", Channel: channel, Campaign: campaign,
				IdempotencyKey: "meta:" + v.LeadgenID,
			})
			if err != nil {
				out.Skipped = append(out.Skipped, v.LeadgenID+": "+err.Error())
				continue
			}
			out.Created = append(out.Created, res.Lead.ID)
		}
	}
	return out, nil
}
