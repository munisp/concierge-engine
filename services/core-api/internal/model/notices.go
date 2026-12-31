package model

import "time"

// Guest e-mails (DDPortugal, 2026-12-21): the booking confirmation, the chauffeur's details a set time before
// pickup, and the cancellation confirmation — each with the business's own terms, in English or Portuguese.
const (
	NoticeConfirmation = "confirmation"
	NoticeChauffeur    = "chauffeur"
	NoticeCancellation = "cancellation"
	// DDPortugal TRK-05 (2026-12-30): trip and change messages, with the live tracking link.
	NoticeOnTheWay = "on_the_way"
	NoticeArrived  = "arrived"
	NoticeChanged  = "changed"
	// NoticeJob (DDPortugal DSP-02): the job e-mail to the chauffeur, with the link to the job page.
	NoticeJob = "job"
)

// NoticeSettings: per business. No row (or Enabled false) = nothing is sent.
type NoticeSettings struct {
	TenantID             string            `json:"tenant_id"`
	Enabled              bool              `json:"enabled"`
	ConfirmationOff      bool              `json:"confirmation_off,omitempty"`
	ChauffeurOff         bool              `json:"chauffeur_off,omitempty"`
	CancellationOff      bool              `json:"cancellation_off,omitempty"`
	OnTheWayOff          bool              `json:"on_the_way_off,omitempty"`
	ArrivedOff           bool              `json:"arrived_off,omitempty"`
	ChangedOff           bool              `json:"changed_off,omitempty"`
	ChauffeurHoursBefore int               `json:"chauffeur_hours_before,omitempty"` // 0 = 24
	CopyTo               string            `json:"copy_to,omitempty"`                // the business's own inbox
	ReplyTo              string            `json:"reply_to,omitempty"`
	ContactPhone         string            `json:"contact_phone,omitempty"` // "call ... for urgent matters"
	DefaultLang          string            `json:"default_lang,omitempty"`  // en | pt; the guest's own language wins
	Terms                map[string]string `json:"terms,omitempty"`         // lang -> terms text (blank line = new paragraph)
	GroundRules          map[string]string `json:"ground_rules,omitempty"`  // lang -> shorter rules for the chauffeur e-mail
	// DDPortugal 2026-12-30: the business's logo (https) at the top of every e-mail, and an optional message
	// of its own per e-mail, keyed "<kind>.<lang>" (e.g. "confirmation.en").
	LogoURL   string            `json:"logo_url,omitempty"`
	// 2026-12-30: also send the guest the tracking link by WhatsApp and/or SMS with the confirmation,
	// chauffeur-details and on-the-way e-mails.
	TrackWhatsApp bool `json:"track_whatsapp,omitempty"`
	TrackSMS      bool `json:"track_sms,omitempty"`
	Messages  map[string]string `json:"messages,omitempty"`
	UpdatedAt time.Time         `json:"updated_at"`
}

// BookingNotice: one e-mail sent (or not) for a booking. Key makes automatic sends happen once:
// "confirmation", "chauffeur:<crew id>" (a new chauffeur means a new e-mail), "cancellation", "manual:<id>".
type BookingNotice struct {
	TenantID   string    `json:"tenant_id"`
	BookingID  string    `json:"booking_id"`
	Key        string    `json:"key"`
	Kind       string    `json:"kind"`
	Lang       string    `json:"lang"`
	Recipients []string  `json:"recipients"`
	Status     string    `json:"status"` // sent | sandbox | held:<why> | skipped:<why>
	Subject    string    `json:"subject"`
	SentAt     time.Time `json:"sent_at"`
	// DDPortugal TRK-06: the provider's message id, the latest delivery report for it (derived on read) and
	// whether someone needs to follow it up (not sent, held, no address, or reported failed).
	ExternalRef string `json:"external_ref,omitempty"`
	Delivery    string `json:"delivery,omitempty"`
	FollowUp    string `json:"follow_up,omitempty"`
	// Channel is derived from the key on read: "email", or "whatsapp" / "sms" for the tracking-link messages.
	Channel string `json:"channel,omitempty"`
}
