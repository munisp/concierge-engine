package domain

// Tracking link by WhatsApp and SMS (2026-12-30). With the confirmation, chauffeur-details and on-the-way e-mails
// the guest can also get a short message with the same tracking link, if the business switched the channel on
// (notice settings track_whatsapp / track_sms). Each message is recorded like an e-mail, under the e-mail's key
// plus "/whatsapp" or "/sms", so it goes once and shows in the booking's list with its channel.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// channelOfKey: "email" for e-mails, "whatsapp" / "sms" for the tracking-link messages.
func channelOfKey(key string) string {
	switch {
	case strings.HasSuffix(key, "/whatsapp"):
		return "whatsapp"
	case strings.HasSuffix(key, "/sms"):
		return "sms"
	}
	return "email"
}

var linkMsgWords = map[string]map[string]string{
	"en": {
		model.NoticeConfirmation: "%s: your booking %s for %s at %s is confirmed. Follow it here: %s",
		model.NoticeChauffeur:    "%s: your chauffeur for %s at %s is %s%s. Follow your booking here: %s",
		model.NoticeOnTheWay:     "%s: %s is on the way to you. See the car on the map: %s",
		"your_chauffeur":         "your chauffeur",
	},
	"pt": {
		model.NoticeConfirmation: "%s: a sua reserva %s para %s às %s está confirmada. Acompanhe aqui: %s",
		model.NoticeChauffeur:    "%s: o seu motorista para %s às %s é %s%s. Acompanhe a reserva aqui: %s",
		model.NoticeOnTheWay:     "%s: %s está a caminho. Veja a viatura no mapa: %s",
		"your_chauffeur":         "o seu motorista",
	},
}

// linkMessage is the short text for one notice, or "" when this notice carries no tracking-link message.
func (v *noticeView) linkMessage() string {
	if v.TrackURL == "" {
		return ""
	}
	w := linkMsgWords[v.Lang]
	if w == nil {
		w = linkMsgWords["en"]
	}
	day, at := fmtDay(v.Pickup, v.Lang), v.Pickup.Format("15:04")
	first := firstName(v.Chauffeur)
	switch v.Kind {
	case model.NoticeConfirmation:
		return fmt.Sprintf(w[model.NoticeConfirmation], v.Business, v.Ref, day, at, v.TrackURL)
	case model.NoticeChauffeur:
		if first == "" {
			return ""
		}
		car := ""
		if v.Vehicle != "" {
			car = ", " + v.Vehicle
			if v.Plate != "" {
				car += " " + v.Plate
			}
		}
		return fmt.Sprintf(w[model.NoticeChauffeur], v.Business, day, at, first, car, v.TrackURL)
	case model.NoticeOnTheWay:
		if first == "" {
			first = w["your_chauffeur"]
		}
		return fmt.Sprintf(w[model.NoticeOnTheWay], v.Business, first, v.TrackURL)
	}
	return ""
}

// sendLinkMessages sends and records the WhatsApp / SMS tracking-link messages for one automatic notice.
func (svc *NoticeService) sendLinkMessages(ctx context.Context, st *model.NoticeSettings, v *noticeView, key string) {
	if !st.TrackWhatsApp && !st.TrackSMS {
		return
	}
	body := v.linkMessage()
	if body == "" {
		return
	}
	for _, ch := range []struct {
		on        bool
		name, url string
	}{{st.TrackWhatsApp, "whatsapp", svc.waURL}, {st.TrackSMS, "sms", svc.smsURL}} {
		if !ch.on {
			continue
		}
		if ch.name == "whatsapp" && v.Kind == model.NoticeConfirmation && v.PartnerSourced {
			continue // the partner-booking WhatsApp confirmation (channels64) already carried the link
		}
		k := key + "/" + ch.name
		if has, _ := svc.s.Store.Notices().Has(ctx, v.TenantID, v.BookingID, k); has {
			continue
		}
		n := &model.BookingNotice{TenantID: v.TenantID, BookingID: v.BookingID, Key: k, Kind: v.Kind, Lang: v.Lang,
			Subject: body, SentAt: svc.s.Now()}
		phone := normalizePhone(v.PassengerPhone)
		switch {
		case phone == "":
			n.Status = "skipped:no-phone"
		case ch.url == "":
			n.Status = "skipped:no-adapter"
		default:
			n.Recipients = []string{phone}
			n.Status, n.ExternalRef = sendLinkMessage(ctx, ch.name, ch.url, v.TenantID, phone, body, v.ClientID)
		}
		if err := svc.s.Store.Notices().Record(ctx, n); err != nil && err != httpx.ErrConflict {
			continue
		}
		svc.s.Events.Emit(ctx, v.TenantID, "booking", v.BookingID, "notice.sent",
			map[string]any{"kind": v.Kind, "key": k, "status": n.Status, "channel": ch.name})
	}
}

// normalizePhone keeps a leading + and the digits; "" when too short to be a phone number.
func normalizePhone(p string) string {
	var b strings.Builder
	for i, r := range strings.TrimSpace(p) {
		if (r >= '0' && r <= '9') || (r == '+' && i == 0) {
			b.WriteRune(r)
		}
	}
	if len(strings.TrimPrefix(b.String(), "+")) < 7 {
		return ""
	}
	return b.String()
}

// sendLinkMessage posts one message to the WhatsApp or SMS adapter (/v1/send). WhatsApp goes as the approved
// "booking_update" template (the guest has usually not written in the last 24 hours) with the text as its one
// parameter. Status "sandbox" when the adapter only recorded it.
func sendLinkMessage(ctx context.Context, channel, baseURL, tenantID, phone, body, clientID string) (status, ref string) {
	m := map[string]any{"tenant_id": tenantID, "body": body}
	if channel == "whatsapp" {
		m["contact"], m["template"], m["params"] = phone, "booking_update", []string{body}
	} else {
		m["to"], m["client_id"] = phone, clientID
	}
	payload, _ := json.Marshal(m)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(baseURL, "/")+"/v1/send", strings.NewReader(string(payload)))
	if err != nil {
		return "failed:" + err.Error(), ""
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return "failed:adapter unreachable", ""
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Sprintf("failed:adapter returned %d", resp.StatusCode), ""
	}
	var ar struct {
		Mode      string `json:"mode"`
		Reason    string `json:"reason"`
		Sandbox   bool   `json:"sandbox"`
		MessageID string `json:"message_id"`
		Body      struct {
			Messages []struct {
				ID string `json:"id"`
			} `json:"messages"`
		} `json:"body"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&ar)
	if ar.Mode == "held" {
		return "held:" + ar.Reason, ""
	}
	ref = ar.MessageID
	if len(ar.Body.Messages) > 0 {
		ref = ar.Body.Messages[0].ID
	}
	if ar.Sandbox {
		return "sandbox", ref
	}
	return "sent", ref
}
