package domain

// Guest e-mails (DDPortugal, 2026-12-21). Three automatic e-mails, as the business's current booking system
// sends them:
//   - confirmation, when a booking is confirmed: every booking detail and the business's terms;
//   - chauffeur details, a set time before pickup (24 h unless the business says otherwise): chauffeur,
//     phone, car and plate — and again if the chauffeur changes;
//   - cancellation, when a confirmed booking is cancelled: what was cancelled and the fee, if any.
// They go to the guest, the booking's billing contact and the partner who booked, with a copy to the
// business's own inbox; in Portuguese when the guest's language is Portuguese. Nothing is sent until the
// business switches the e-mails on, and each kind can be switched off on its own.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net/mail"

	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

const DefaultChauffeurHoursBefore = 24

type NoticeService struct {
	s        *Services
	emailURL string
	waURL    string // tracking-link messages by WhatsApp; empty = not set up
	smsURL   string // and by SMS
	sync     bool // tests: send in the caller's goroutine
}

// Settings: the business's e-mail settings; switched off when never set.
func (svc *NoticeService) Settings(ctx context.Context, tenantID string) *model.NoticeSettings {
	if n, err := svc.s.Store.Notices().GetSettings(ctx, tenantID); err == nil {
		return n
	}
	return &model.NoticeSettings{TenantID: tenantID}
}

func validEmail(e string) bool {
	a, err := mail.ParseAddress(e)
	return err == nil && a.Address == e
}

func (svc *NoticeService) PutSettings(ctx context.Context, n *model.NoticeSettings) (*model.NoticeSettings, error) {
	for _, e := range []string{n.CopyTo, n.ReplyTo} {
		if e != "" && !validEmail(e) {
			return nil, httpx.ErrValidation
		}
	}
	if n.ChauffeurHoursBefore < 0 || n.ChauffeurHoursBefore > 7*24 || len(n.ContactPhone) > 30 {
		return nil, httpx.ErrValidation
	}
	if n.DefaultLang != "" && n.DefaultLang != "en" && n.DefaultLang != "pt" {
		return nil, httpx.ErrValidation
	}
	if n.LogoURL != "" && (!strings.HasPrefix(n.LogoURL, "https://") || len(n.LogoURL) > 500 || strings.ContainsAny(n.LogoURL, " \"<>")) {
		return nil, httpx.ErrValidation
	}
	for k, v := range n.Messages {
		kind, lang, ok := strings.Cut(k, ".")
		if !ok || !validNoticeKind(kind) || (lang != "en" && lang != "pt") || len(v) > 2000 {
			return nil, httpx.ErrValidation
		}
	}
	for _, m := range []map[string]string{n.Terms, n.GroundRules} {
		for k, v := range m {
			if (k != "en" && k != "pt") || len(v) > 20000 {
				return nil, httpx.ErrValidation
			}
		}
	}
	n.UpdatedAt = svc.s.Now()
	if err := svc.s.Store.Notices().PutSettings(ctx, n); err != nil {
		return nil, err
	}
	svc.s.Events.Emit(ctx, n.TenantID, "tenant", n.TenantID, "notices.settings_updated", map[string]any{"enabled": n.Enabled})
	return n, nil
}

func (svc *NoticeService) ForBooking(ctx context.Context, tenantID, bookingID string) ([]model.BookingNotice, error) {
	list, err := svc.s.Store.Notices().ForBooking(ctx, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	for i := range list {
		svc.withDelivery(ctx, tenantID, &list[i])
	}
	return list, nil
}

// withDelivery (DDPortugal TRK-06) adds the latest delivery report and whether the e-mail needs following up.
func (svc *NoticeService) withDelivery(ctx context.Context, tenantID string, n *model.BookingNotice) {
	n.Channel = channelOfKey(n.Key)
	if n.ExternalRef != "" && svc.s.Receipts != nil {
		if rs, err := svc.s.Receipts.For(ctx, tenantID, n.ExternalRef); err == nil {
			for _, r := range rs {
				if n.Delivery == "" || r.Status == "failed" || (n.Delivery != "failed" && r.Status != "sent") {
					n.Delivery = r.Status
				}
			}
		}
	}
	switch {
	case n.Delivery == "failed":
		n.FollowUp = "the provider reported it was not delivered"
	case strings.HasPrefix(n.Status, "failed"):
		n.FollowUp = "it could not be sent"
	case strings.HasPrefix(n.Status, "held"):
		n.FollowUp = "it was held back"
	case n.Status == "skipped:no-email":
		n.FollowUp = "nobody on the booking has an e-mail address"
	case n.Status == "skipped:no-adapter":
		n.FollowUp = "e-mail sending is not set up"
	}
}

// FollowUps (DDPortugal TRK-06): guest e-mails of the last days that did not reach anyone and were not later
// sent successfully for the same booking and kind.
func (svc *NoticeService) FollowUps(ctx context.Context, tenantID string, days int) ([]model.BookingNotice, error) {
	if days <= 0 || days > 90 {
		days = 14
	}
	list, err := svc.s.Store.Notices().Recent(ctx, tenantID, svc.s.Now().AddDate(0, 0, -days), 2000)
	if err != nil {
		return nil, err
	}
	okLater := map[string]bool{} // booking/kind sent fine afterwards (list is newest first)
	out := []model.BookingNotice{}
	for i := range list {
		n := &list[i]
		if n.Kind == model.NoticeJob || channelOfKey(n.Key) != "email" {
			continue // the chauffeur's job e-mail and the tracking-link texts are not e-mails to follow up
		}
		svc.withDelivery(ctx, tenantID, n)
		k := n.BookingID + "/" + n.Kind
		if n.FollowUp == "" {
			okLater[k] = true
			continue
		}
		if !okLater[k] {
			out = append(out, *n)
		}
	}
	return out, nil
}

func validNoticeKind(k string) bool {
	switch k {
	case model.NoticeConfirmation, model.NoticeChauffeur, model.NoticeCancellation, model.NoticeOnTheWay, model.NoticeArrived, model.NoticeChanged, model.NoticeJob:
		return true
	}
	return false
}

func kindOff(st *model.NoticeSettings, kind string) bool {
	switch kind {
	case model.NoticeConfirmation:
		return st.ConfirmationOff
	case model.NoticeChauffeur:
		return st.ChauffeurOff
	case model.NoticeCancellation:
		return st.CancellationOff
	case model.NoticeOnTheWay:
		return st.OnTheWayOff
	case model.NoticeArrived:
		return st.ArrivedOff
	case model.NoticeChanged:
		return st.ChangedOff
	case model.NoticeJob:
		return false // the chauffeur always gets the job while guest e-mails are on
	}
	return true
}

// Dispatch sends off the request path (a slow mail server never holds up a booking).
func (svc *NoticeService) Dispatch(tenantID, bookingID, kind, key string) {
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_, _ = svc.Send(ctx, tenantID, bookingID, kind, key, false)
	}
	if svc.sync {
		run()
		return
	}
	go run()
}

// Send builds and sends one e-mail and records it. Automatic sends (manual false) respect the settings and
// happen once per key; a manual send (staff "send again") always goes.
func (svc *NoticeService) Send(ctx context.Context, tenantID, bookingID, kind, key string, manual bool) (*model.BookingNotice, error) {
	st := svc.Settings(ctx, tenantID)
	if !manual {
		if !st.Enabled || kindOff(st, kind) {
			return nil, nil
		}
		if has, _ := svc.s.Store.Notices().Has(ctx, tenantID, bookingID, key); has {
			return nil, nil
		}
	}
	v, err := svc.gather(ctx, tenantID, bookingID, kind, "")
	if err != nil {
		return nil, err
	}
	if kind == model.NoticeJob && len(v.To) == 0 {
		return nil, nil // chauffeur without an e-mail: they see the job on their job page and in the driver app
	}
	subject, text, htm := v.render()
	atts := []map[string]string{}
	for _, f := range v.files() {
		atts = append(atts, map[string]string{"filename": f.Name, "content_type": f.ContentType, "content_b64": base64.StdEncoding.EncodeToString(f.Data)})
	}
	n := &model.BookingNotice{TenantID: tenantID, BookingID: bookingID, Key: key, Kind: kind, Lang: v.Lang,
		Recipients: v.To, Subject: subject, SentAt: svc.s.Now()}
	switch {
	case len(v.To) == 0:
		n.Status = "skipped:no-email"
	case svc.emailURL == "":
		n.Status = "skipped:no-adapter"
	default:
		payload, _ := json.Marshal(map[string]any{"tenant_id": tenantID, "to": v.To[0], "cc": append(v.To[1:], ccOf(st, v.To)...),
			"subject": subject, "body": text, "html": htm, "reply_to": st.ReplyTo, "from_name": v.Business, "attachments": atts})
		status, detail, ref := postToAdapter(ctx, svc.emailURL, payload)
		n.Status, n.ExternalRef = status, ref
		if status == "sent" && detail == "sandbox" {
			n.Status = "sandbox"
		} else if status != "sent" {
			n.Status = status + ":" + detail
		}
	}
	if err := svc.s.Store.Notices().Record(ctx, n); err != nil && err != httpx.ErrConflict {
		return nil, err
	}
	svc.s.Events.Emit(ctx, tenantID, "booking", bookingID, "notice.sent",
		map[string]any{"kind": kind, "key": key, "status": n.Status, "recipients": len(n.Recipients), "manual": manual})
	if !manual {
		svc.sendLinkMessages(ctx, st, v, key)
	}
	return n, nil
}

func ccOf(st *model.NoticeSettings, to []string) []string {
	if st.CopyTo == "" {
		return nil
	}
	for _, t := range to {
		if strings.EqualFold(t, st.CopyTo) {
			return nil
		}
	}
	return []string{st.CopyTo}
}

// Preview renders an e-mail without sending it (lang "" = as it would go out).
func (svc *NoticeService) Preview(ctx context.Context, tenantID, bookingID, kind, lang string) (subject, text, htm string, to []string, err error) {
	v, err := svc.gather(ctx, tenantID, bookingID, kind, lang)
	if err != nil {
		return "", "", "", nil, err
	}
	s, t, h := v.render()
	return s, t, h, v.To, nil
}

// Files: the attachments that go with an e-mail, as they would go out (lang "" = the guest's language).
func (svc *NoticeService) Files(ctx context.Context, tenantID, bookingID, kind, lang string) ([]NoticeFile, error) {
	v, err := svc.gather(ctx, tenantID, bookingID, kind, lang)
	if err != nil {
		return nil, err
	}
	return v.files(), nil
}

// SweepChauffeur sends the chauffeur e-mail for trips whose pickup is within the business's window and that
// have a chauffeur. Every minute per business; a new chauffeur on a trip gets a new e-mail.
func (svc *NoticeService) SweepChauffeur(ctx context.Context, tenantID string) (int, error) {
	st := svc.Settings(ctx, tenantID)
	if !st.Enabled || st.ChauffeurOff {
		return 0, nil
	}
	hours := st.ChauffeurHoursBefore
	if hours == 0 {
		hours = DefaultChauffeurHoursBefore
	}
	list, err := svc.s.Store.Dispatch().ListAssignments(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	now, sent := svc.s.Now(), 0
	for _, a := range list {
		// ACKNOWLEDGED too: a chauffeur who confirms the job within the minute between sweeps must not stop the e-mail.
		if a.CrewMemberID == "" || (a.Status != "ASSIGNED" && a.Status != "PARTNER_ACCEPTED" && a.Status != "ACKNOWLEDGED") {
			continue
		}
		pickup := a.StartAt
		if pickup.IsZero() {
			continue
		}
		if now.Before(pickup.Add(-time.Duration(hours)*time.Hour)) || now.After(pickup) {
			continue
		}
		key := model.NoticeChauffeur + ":" + a.CrewMemberID
		if has, _ := svc.s.Store.Notices().Has(ctx, tenantID, a.BookingID, key); has {
			continue
		}
		if n, err := svc.Send(ctx, tenantID, a.BookingID, model.NoticeChauffeur, key, false); err == nil && n != nil {
			sent++
		}
	}
	return sent, nil
}

// ------------------------------------------------------------------ building the e-mail

type noticeView struct {
	Kind, Lang, Business, ContactPhone, ContactEmail string
	TrackURL                                         string // DDPortugal TRK-05: on-the-way and arrived e-mails
	JobURL                                           string // DDPortugal DSP-02: the chauffeur's job page
	LogoURL, Account, ChauffeurPhoto, Custom         string // DDPortugal 2026-12-30: as in the business's current e-mails
	To                                               []string
	Ref                                              string
	CreatedOn, Pickup                                time.Time
	Item                                             model.ServiceItem
	Service, Passenger, PassengerPhone, Company      string
	Chauffeur, ChauffeurPhone, Vehicle, Plate        string
	HoursBefore                                      int
	Charge                                           *model.CancellationCharge
	Terms                                            string
	TenantID, BookingID, ClientID                    string // for the tracking-link messages
	PartnerSourced                                   bool   // the partner-booking WhatsApp already carried the link
}

func pickLang(locale, def string) string {
	if strings.HasPrefix(strings.ToLower(locale), "pt") {
		return "pt"
	}
	if def == "pt" {
		return "pt"
	}
	return "en"
}

func (svc *NoticeService) gather(ctx context.Context, tenantID, bookingID, kind, lang string) (*noticeView, error) {
	if !validNoticeKind(kind) {
		return nil, httpx.ErrValidation
	}
	st := svc.Settings(ctx, tenantID)
	t, err := svc.s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	b, err := svc.s.Store.Bookings().Get(ctx, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	r, err := svc.s.Store.Requests().Get(ctx, tenantID, b.RequestID)
	if err != nil {
		return nil, err
	}
	v := &noticeView{Kind: kind, Business: t.Name, ContactPhone: st.ContactPhone, ContactEmail: st.ReplyTo,
		Ref: strings.ToUpper(b.ID[:8]), CreatedOn: b.CreatedAt, HoursBefore: st.ChauffeurHoursBefore,
		TenantID: tenantID, BookingID: bookingID, ClientID: r.ClientID,
		PartnerSourced: b.SourcePartnerID != "" && b.SourceKind != "" && b.SourceKind != model.SourceDirect}
	if v.HoursBefore == 0 {
		v.HoursBefore = DefaultChauffeurHoursBefore
	}
	zone := TenantZone(t, "")
	to := []string{}
	add := func(e string) {
		if e == "" || !validEmail(e) {
			return
		}
		for _, x := range to {
			if strings.EqualFold(x, e) {
				return
			}
		}
		to = append(to, e)
	}
	locale := ""
	if c, err := svc.s.Store.Clients().Get(ctx, tenantID, r.ClientID); err == nil {
		v.Passenger, v.PassengerPhone, locale = c.FullName, c.Phone, c.Locale
		add(c.Email)
	}
	if len(r.Items) > 0 {
		v.Item = r.Items[0]
		v.Pickup = time.Unix(v.Item.PickupAt, 0).In(zone)
		add(v.Item.Attributes["guest_email"]) // the guest e-mail typed on a staff booking
		add(v.Item.BillingEmail)
		if id := v.Item.Attributes["catalog_service_id"]; id != "" {
			if cs, err := svc.s.Store.Catalog().Get(ctx, tenantID, id); err == nil {
				v.Service = cs.Name
			}
		}
		if v.Item.ClientReference == "" {
			v.Item.ClientReference = v.Item.Attributes["partner_ref"]
		}
	}
	if b.SourcePartnerID != "" {
		if p, err := svc.s.Store.Partners().Get(ctx, tenantID, b.SourcePartnerID); err == nil {
			v.Company = p.Name
			v.Account = strings.ToUpper(p.ID[:min(8, len(p.ID))])
			add(p.Email)
		}
	}
	v.To = to
	if lang == "" {
		lang = pickLang(locale, st.DefaultLang)
	}
	v.Lang = lang
	// The confirmation and chauffeur e-mails carry the booking's own tracking link: the booking before dispatch,
	// then its trip live (it follows a change of chauffeur).
	if kind == model.NoticeConfirmation || kind == model.NoticeChauffeur {
		v.TrackURL = svc.s.ConsoleBase() + "/track?token=" + svc.s.Trips.BookingTrackTokenFor(tenantID, b.ID)
	}
	if a := svc.latestAssignment(ctx, tenantID, b.ID); a != nil {
		if kind == model.NoticeOnTheWay || kind == model.NoticeArrived {
			v.TrackURL = svc.s.ConsoleBase() + "/track?token=" + svc.s.Trips.ClientTokenFor(tenantID, a.ID)
		}
		if crew, err := svc.s.Store.Dispatch().ListCrew(ctx, tenantID); err == nil {
			for _, c := range crew {
				if c.ID == a.CrewMemberID {
					v.Chauffeur, v.ChauffeurPhone, v.ChauffeurPhoto = c.FullName, c.Phone, c.PhotoURL
					if kind == model.NoticeJob {
						v.To = nil
						if validEmail(c.Email) {
							v.To = []string{c.Email}
						}
						v.JobURL = svc.s.ConsoleBase() + "/chauffeur?token=" + svc.s.Trips.TokenFor(tenantID, a.ID)
					}
				}
			}
		}
		if fleet, err := svc.s.Store.Dispatch().ListFleet(ctx, tenantID); err == nil {
			for _, f := range fleet {
				if f.ID == a.FleetResourceID {
					v.Vehicle, v.Plate = f.Label, f.Plate
				}
			}
		}
	}
	if kind == model.NoticeJob && v.JobURL == "" {
		v.To = nil // no chauffeur on the booking: nobody to tell
	}
	if kind == model.NoticeCancellation {
		if c, err := svc.s.Store.Cancellations().Get(ctx, tenantID, b.ID); err == nil {
			v.Charge = c
		}
	}
	src := st.Terms
	if kind == model.NoticeChauffeur {
		src = st.GroundRules
	}
	v.LogoURL = st.LogoURL
	v.Custom = st.Messages[kind+"."+lang]
	if v.Custom == "" {
		v.Custom = st.Messages[kind+".en"]
	}
	v.Terms = src[lang]
	if v.Terms == "" {
		v.Terms = src["en"]
	}
	return v, nil
}

func (svc *NoticeService) latestAssignment(ctx context.Context, tenantID, bookingID string) *model.Assignment {
	list, err := svc.s.Store.Dispatch().AssignmentsForBookings(ctx, tenantID, []string{bookingID})
	if err != nil {
		return nil
	}
	var best *model.Assignment
	for i := range list {
		if list[i].Status == "CANCELLED_TRIP" {
			continue
		}
		if best == nil || list[i].CreatedAt.After(best.CreatedAt) {
			best = &list[i]
		}
	}
	return best
}

var noticeWords = map[string]map[string]string{
	"en": {
		"subj_confirmation": "Reservation confirmation %s — %s", "subj_chauffeur": "Chauffeur assigned for booking %s — %s",
		"subj_cancellation": "Cancellation confirmation — booking %s — %s",
		"head_confirmation": "Reservation confirmation", "head_chauffeur": "Chauffeur assigned", "head_cancellation": "Reservation cancelled",
		"intro_confirmation": "Thank you for travelling with %s. Please check that all the information below is correct and tell us straight away if anything needs changing.",
		"intro_chauffeur":    "A chauffeur has been assigned to your booking. We make every effort to keep the chauffeur and vehicle below; if we ever need to change them, we will send you the new details straight away.",
		"intro_cancellation": "This confirms that your booking %s has been cancelled. Please check the details below.",
		"contact":            "Questions or changes: %s.", "urgent": "For urgent matters call %s.",
		"no_chauffeur_yet": "No chauffeur details yet? Rest assured: the chauffeur's name, phone and vehicle will be sent to you %d hours before pick-up.",
		"fee":              "Cancellation fee: %s (%d%% of %s).", "no_fee": "No cancellation fee applies.",
		"Booking": "Booking", "Created on": "Created on", "Client reference": "Client reference", "Company": "Company",
		"Pick-up date": "Pick-up date", "Pick-up time": "Pick-up time", "Service": "Service", "Hours": "Service hours",
		"Passenger": "Passenger", "Phone": "Phone number", "Passengers": "No. of passengers", "Child seat": "Child seat",
		"Flight": "Flight", "Vehicle type": "Vehicle type", "Billing": "Billing contact", "Payment": "Payment method",
		"Pick-up": "Pick-up", "Stops": "Additional stops", "Drop-off": "Drop-off", "Notes": "Notes",
		"Chauffeur": "Chauffeur", "Chauffeur phone": "Chauffeur phone", "Vehicle": "Vehicle", "Plate": "Licence plate",
		"wait": "wait", "Terms": "Terms & Conditions", "Rules": "Ground rules",
		"subj_on_the_way": "Your chauffeur is on the way — booking %s — %s", "subj_arrived": "Your chauffeur has arrived — booking %s — %s",
		"subj_changed":    "Booking %s updated — %s",
		"head_on_the_way": "Chauffeur on the way", "head_arrived": "Chauffeur arrived", "head_changed": "Booking updated",
		"intro_on_the_way": "Your chauffeur has left and is on the way to the pick-up point.",
		"intro_arrived":    "Your chauffeur has arrived at the pick-up point and is waiting for you.",
		"intro_changed":    "Booking %s has been updated. Please check the new details below and tell us straight away if anything is not right.",
		"track":            "Follow your chauffeur live: %s",
		"track_booking":    "Follow your booking here; your chauffeur and the car appear on the same page once assigned: %s",
		"btn_track":        "Track your booking",
		"btn_job":          "Open your job page",
		"subj_job":         "New job %s — %s", "head_job": "New job",
		"Account": "Account number", "Airport": "Airport", "Airline": "Airline", "dear": "Dear %s,", "Chauffeur photo": "Chauffeur photo",
		"attached":        "Your reservation is attached as a PDF, with a calendar entry for the pick-up.",
		"attached_cancel": "A calendar update is attached to remove the pick-up from your calendar.",
		"intro_job":       "You have been given this job. Open your job page to confirm it and update the trip as you go:",
	},
	"pt": {
		"subj_confirmation": "Confirmação de reserva %s — %s", "subj_chauffeur": "Motorista atribuído à reserva %s — %s",
		"subj_cancellation": "Confirmação de cancelamento — reserva %s — %s",
		"head_confirmation": "Confirmação de reserva", "head_chauffeur": "Motorista atribuído", "head_cancellation": "Reserva cancelada",
		"intro_confirmation": "Obrigado por viajar com a %s. Por favor confirme que toda a informação abaixo está correta e avise-nos de imediato se algo precisar de ser alterado.",
		"intro_chauffeur":    "Foi atribuído um motorista à sua reserva. Fazemos todos os possíveis para manter o motorista e a viatura indicados; se for necessário alterá-los, enviamos-lhe de imediato os novos dados.",
		"intro_cancellation": "Confirmamos que a sua reserva %s foi cancelada. Por favor verifique os dados abaixo.",
		"contact":            "Dúvidas ou alterações: %s.", "urgent": "Para assuntos urgentes ligue %s.",
		"no_chauffeur_yet": "Ainda sem dados do motorista? Fique descansado: o nome, o telefone e a viatura do motorista ser-lhe-ão enviados %d horas antes da recolha.",
		"fee":              "Taxa de cancelamento: %s (%d%% de %s).", "no_fee": "Não se aplica taxa de cancelamento.",
		"Booking": "Reserva", "Created on": "Criada em", "Client reference": "Referência do cliente", "Company": "Empresa",
		"Pick-up date": "Data de recolha", "Pick-up time": "Hora de recolha", "Service": "Serviço", "Hours": "Horas de serviço",
		"Passenger": "Passageiro", "Phone": "Telefone", "Passengers": "N.º de passageiros", "Child seat": "Cadeira de criança",
		"Flight": "Voo", "Vehicle type": "Tipo de viatura", "Billing": "Contacto de faturação", "Payment": "Método de pagamento",
		"Pick-up": "Recolha", "Stops": "Paragens adicionais", "Drop-off": "Destino", "Notes": "Notas",
		"Chauffeur": "Motorista", "Chauffeur phone": "Telefone do motorista", "Vehicle": "Viatura", "Plate": "Matrícula",
		"wait": "espera", "Terms": "Termos e Condições", "Rules": "Regras",
		"subj_on_the_way": "O seu motorista está a caminho — reserva %s — %s", "subj_arrived": "O seu motorista chegou — reserva %s — %s",
		"subj_changed":    "Reserva %s atualizada — %s",
		"head_on_the_way": "Motorista a caminho", "head_arrived": "Motorista chegou", "head_changed": "Reserva atualizada",
		"intro_on_the_way": "O seu motorista já saiu e está a caminho do local de recolha.",
		"intro_arrived":    "O seu motorista chegou ao local de recolha e está à sua espera.",
		"intro_changed":    "A reserva %s foi atualizada. Por favor verifique os novos dados abaixo e avise-nos de imediato se algo não estiver correto.",
		"track":            "Acompanhe o seu motorista em tempo real: %s",
		"track_booking":    "Acompanhe a sua reserva aqui; o seu motorista e a viatura aparecem na mesma página assim que forem atribuídos: %s",
		"btn_track":        "Acompanhar a reserva",
		"btn_job":          "Abrir a página do serviço",
		"subj_job":         "Novo serviço %s — %s", "head_job": "Novo serviço",
		"Account": "N.º de conta", "Airport": "Aeroporto", "Airline": "Companhia aérea", "dear": "Caro(a) %s,", "Chauffeur photo": "Fotografia do motorista",
		"attached":        "Segue em anexo a sua reserva em PDF, com uma entrada de calendário para a recolha.",
		"attached_cancel": "Segue em anexo uma atualização de calendário para retirar a recolha do seu calendário.",
		"intro_job":       "Foi-lhe atribuído este serviço. Abra a página do serviço para o confirmar e atualizar a viagem:",
	},
}

var ptMonths = []string{"", "jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"}
var ptDays = []string{"dom", "seg", "ter", "qua", "qui", "sex", "sáb"}

func fmtDay(t time.Time, lang string) string {
	if lang == "pt" {
		return fmt.Sprintf("%s %d %s %d", ptDays[t.Weekday()], t.Day(), ptMonths[t.Month()], t.Year())
	}
	return t.Format("Mon 2 Jan 2006")
}

func fmtMoney(minor int64, cur string) string {
	return fmt.Sprintf("%s %d.%02d", cur, minor/100, abs64(minor)%100)
}

func fmtWait(m int, lang string) string {
	if m <= 0 {
		return ""
	}
	w := noticeWords[lang]["wait"]
	if m < 60 {
		return fmt.Sprintf(" (%s %d min)", w, m)
	}
	return fmt.Sprintf(" (%s %d h %02d min)", w, m/60, m%60)
}

type noticeRow struct{ k, v string }

func (v *noticeView) rows() []noticeRow {
	w := noticeWords[v.Lang]
	it := v.Item
	rows := []noticeRow{{w["Booking"], v.Ref}, {w["Created on"], fmtDay(v.CreatedOn, v.Lang)},
		{w["Client reference"], it.ClientReference}, {w["Company"], v.Company}, {w["Account"], v.Account}}
	if it.PickupAt > 0 {
		rows = append(rows, noticeRow{w["Pick-up date"], fmtDay(v.Pickup, v.Lang)}, noticeRow{w["Pick-up time"], v.Pickup.Format("15:04")})
	}
	hours := ""
	if it.Hours > 0 {
		hours = fmt.Sprint(it.Hours)
	}
	pax := ""
	if it.Passengers > 0 {
		pax = fmt.Sprint(it.Passengers)
	}
	rows = append(rows, noticeRow{w["Service"], v.Service}, noticeRow{w["Hours"], hours},
		noticeRow{w["Passenger"], v.Passenger}, noticeRow{w["Phone"], v.PassengerPhone}, noticeRow{w["Passengers"], pax},
		noticeRow{w["Child seat"], it.ChildSeat},
		noticeRow{w["Vehicle type"], it.VehicleClass}, noticeRow{w["Billing"], it.BillingName}, noticeRow{w["Payment"], it.PaymentMethod},
		noticeRow{w["Pick-up"], it.PickupAddress}, noticeRow{w["Airport"], pickupAirport(it)},
		noticeRow{w["Airline"], flightAirline(it)}, noticeRow{w["Flight"], it.FlightNumber})
	for i, s := range it.Stops {
		rows = append(rows, noticeRow{fmt.Sprintf("%s %d", w["Stops"], i+1), s.Address + fmtWait(s.WaitMinutes, v.Lang)})
	}
	rows = append(rows, noticeRow{w["Drop-off"], it.DropoffAddress}, noticeRow{w["Notes"], it.Notes})
	if v.Kind == model.NoticeJob {
		rows = append(rows, noticeRow{w["Vehicle"], v.Vehicle}, noticeRow{w["Plate"], v.Plate})
	} else if v.Kind == model.NoticeChauffeur || v.Kind == model.NoticeOnTheWay || v.Kind == model.NoticeArrived ||
		((v.Kind == model.NoticeConfirmation || v.Kind == model.NoticeChanged) && v.Chauffeur != "") {
		rows = append(rows, noticeRow{w["Chauffeur"], v.Chauffeur}, noticeRow{w["Chauffeur phone"], v.ChauffeurPhone},
			noticeRow{w["Vehicle"], v.Vehicle}, noticeRow{w["Plate"], v.Plate})
	}
	out := rows[:0]
	for _, r := range rows {
		if strings.TrimSpace(r.v) != "" {
			out = append(out, r)
		}
	}
	return out
}

func (v *noticeView) render() (subject, text, htm string) {
	w := noticeWords[v.Lang]
	who := v.Passenger
	if who == "" {
		who = v.Business
	}
	subject = fmt.Sprintf(w["subj_"+v.Kind], v.Ref, who)
	intro := []string{}
	if v.Passenger != "" && v.Kind != model.NoticeJob {
		intro = append(intro, fmt.Sprintf(w["dear"], v.Passenger))
	} else if v.Kind == model.NoticeJob && v.Chauffeur != "" {
		intro = append(intro, fmt.Sprintf(w["dear"], v.Chauffeur))
	}
	switch v.Kind {
	case model.NoticeConfirmation:
		intro = append(intro, fmt.Sprintf(w["intro_confirmation"], v.Business))
		if v.Chauffeur == "" {
			intro = append(intro, fmt.Sprintf(w["no_chauffeur_yet"], v.HoursBefore))
		}
		if v.TrackURL != "" {
			intro = append(intro, fmt.Sprintf(w["track_booking"], v.TrackURL))
		}
	case model.NoticeChauffeur:
		intro = append(intro, w["intro_chauffeur"])
		if v.TrackURL != "" {
			intro = append(intro, fmt.Sprintf(w["track"], v.TrackURL))
		}
	case model.NoticeOnTheWay, model.NoticeArrived:
		intro = append(intro, w["intro_"+v.Kind])
		if v.TrackURL != "" {
			intro = append(intro, fmt.Sprintf(w["track"], v.TrackURL))
		}
	case model.NoticeChanged:
		intro = append(intro, fmt.Sprintf(w["intro_changed"], v.Ref))
	case model.NoticeJob:
		intro = append(intro, w["intro_job"], v.JobURL)
	case model.NoticeCancellation:
		intro = append(intro, fmt.Sprintf(w["intro_cancellation"], v.Ref))
		if c := v.Charge; c != nil && c.FeeMinor > 0 {
			intro = append(intro, fmt.Sprintf(w["fee"], fmtMoney(c.FeeMinor, c.Currency), c.FeePct, fmtMoney(c.BookingMinor, c.Currency)))
		} else {
			intro = append(intro, w["no_fee"])
		}
	}
	if v.Custom != "" {
		intro = append(intro, v.Custom)
	}
	switch v.Kind {
	case model.NoticeConfirmation, model.NoticeChanged:
		intro = append(intro, w["attached"])
	case model.NoticeCancellation:
		if v.Item.PickupAt > 0 {
			intro = append(intro, w["attached_cancel"])
		}
	}
	if v.ContactEmail != "" {
		intro = append(intro, fmt.Sprintf(w["contact"], v.ContactEmail))
	}
	if v.ContactPhone != "" {
		intro = append(intro, fmt.Sprintf(w["urgent"], v.ContactPhone))
	}
	rows := v.rows()
	termsHead := w["Terms"]
	if v.Kind == model.NoticeChauffeur {
		termsHead = w["Rules"]
	}

	var tb strings.Builder
	fmt.Fprintf(&tb, "%s\n%s\n\n%s\n\n", v.Business, w["head_"+v.Kind], strings.Join(intro, "\n"))
	for _, r := range rows {
		fmt.Fprintf(&tb, "%s: %s\n", r.k, r.v)
	}
	if v.Terms != "" {
		fmt.Fprintf(&tb, "\n%s\n\n%s\n", termsHead, v.Terms)
	}
	text = tb.String()

	e := html.EscapeString
	var hb strings.Builder
	hb.WriteString(`<!DOCTYPE html><html><body style="margin:0;background:#f4f2ee;font-family:Helvetica,Arial,sans-serif;color:#1d1d1f">`)
	hb.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr><td align="center" style="padding:24px">`)
	hb.WriteString(`<table role="presentation" width="640" cellpadding="0" cellspacing="0" style="max-width:640px;background:#fff;border-radius:8px;overflow:hidden">`)
	logo := ""
	if v.LogoURL != "" {
		logo = fmt.Sprintf(`<img src="%s" alt="%s" height="48" style="display:block;height:48px;max-width:240px;margin-bottom:10px;border:0">`, e(v.LogoURL), e(v.Business))
	}
	fmt.Fprintf(&hb, `<tr><td style="background:#1d1d1f;color:#fff;padding:20px 24px">%s<div style="font-size:20px;font-weight:bold">%s</div><div style="font-size:14px;opacity:.8;margin-top:4px">%s %s</div></td></tr>`,
		logo, e(v.Business), e(w["head_"+v.Kind]), e(v.Ref))
	hb.WriteString(`<tr><td style="padding:20px 24px;font-size:15px;line-height:1.5">`)
	for _, p := range intro {
		// Our own links (tracking page, chauffeur's job page) show as a button, not a long address.
		url, label := "", ""
		switch {
		case v.TrackURL != "" && strings.Contains(p, v.TrackURL):
			url, label = v.TrackURL, w["btn_track"]
		case v.JobURL != "" && strings.Contains(p, v.JobURL):
			url, label = v.JobURL, w["btn_job"]
		}
		if url == "" {
			fmt.Fprintf(&hb, `<p style="margin:0 0 10px">%s</p>`, e(p))
			continue
		}
		if before := strings.TrimSuffix(strings.TrimSpace(strings.Replace(p, url, "", 1)), ":"); before != "" {
			fmt.Fprintf(&hb, `<p style="margin:0 0 10px">%s</p>`, e(before))
		}
		fmt.Fprintf(&hb, `<p style="margin:0 0 14px"><a href="%s" style="display:inline-block;background:#1d1d1f;color:#ffffff;text-decoration:none;padding:10px 18px;border-radius:6px;font-weight:bold">%s</a></p>`, e(url), e(label))
	}
	hb.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="border-collapse:collapse;margin-top:8px;font-size:14px">`)
	for _, r := range rows {
		val := e(r.v)
		pickup := r.k == w["Pick-up"] || r.k == w["Airport"] || r.k == w["Airline"] || r.k == w["Flight"]
		// A cancelled booking's addresses are struck through, as in the business's current e-mail.
		if v.Kind == model.NoticeCancellation && (r.k == w["Pick-up"] || r.k == w["Airport"] || r.k == w["Drop-off"] || strings.HasPrefix(r.k, w["Stops"])) {
			val = `<s>` + val + `</s>`
		}
		// The pick-up box: pick-up, airport, airline and flight shaded together.
		bg := ""
		if pickup {
			bg = "background:#f6f1e6;"
		}
		fmt.Fprintf(&hb, `<tr><td style="%sborder:1px solid #e4e0d8;padding:8px 10px;font-weight:bold;width:40%%;vertical-align:top">%s</td><td style="%sborder:1px solid #e4e0d8;padding:8px 10px;white-space:pre-line">%s</td></tr>`, bg, e(r.k), bg, val)
	}
	if v.ChauffeurPhoto != "" && (v.Kind == model.NoticeChauffeur || v.Kind == model.NoticeOnTheWay || v.Kind == model.NoticeArrived) {
		fmt.Fprintf(&hb, `<tr><td style="border:1px solid #e4e0d8;padding:8px 10px;font-weight:bold;vertical-align:top">%s</td><td style="border:1px solid #e4e0d8;padding:8px 10px"><img src="%s" alt="%s" width="120" style="display:block;width:120px;border-radius:6px;border:0"></td></tr>`,
			e(w["Chauffeur photo"]), e(v.ChauffeurPhoto), e(v.Chauffeur))
	}
	hb.WriteString(`</table>`)
	if v.Terms != "" {
		fmt.Fprintf(&hb, `<h3 style="font-size:15px;margin:24px 0 8px">%s</h3>`, e(termsHead))
		for _, para := range strings.Split(strings.ReplaceAll(v.Terms, "\r\n", "\n"), "\n\n") {
			if strings.TrimSpace(para) != "" {
				fmt.Fprintf(&hb, `<p style="margin:0 0 10px;font-size:13px;color:#444;white-space:pre-line">%s</p>`, e(strings.TrimSpace(para)))
			}
		}
	}
	hb.WriteString(`</td></tr></table></td></tr></table></body></html>`)
	return subject, text, hb.String()
}
