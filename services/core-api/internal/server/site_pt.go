package server

// DDPortugal NFR-12 (2026-12-30): the booking request form, its error messages, the thank-you page and the
// privacy and contact pages in Portuguese. The language comes from the page the visitor came from (?lang=,
// carried by the booking button and the form), else their browser when the business has a Portuguese site,
// else the business's first site language.

import (
	"net/http"
	"net/url"
	"strings"

	"concierge-engine/services/core-api/internal/model"
)

func siteLang(r *http.Request, t *model.Tenant) string {
	if v := r.URL.Query().Get("lang"); v != "" && validLocale(t, v) {
		return v
	}
	if r.Method == http.MethodPost {
		if v := r.PostFormValue("lang"); v != "" && validLocale(t, v) {
			return v
		}
	}
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "pt") {
		for _, l := range tenantLocales(t) {
			if strings.HasPrefix(l, "pt") {
				return l
			}
		}
	}
	return defaultLocale(t)
}

// withLang adds ?lang= to a site link for any language but English.
func withLang(u, lang string) string {
	if lang == "" || lang == "en" {
		return u
	}
	sep := "?"
	if strings.Contains(u, "?") {
		sep = "&"
	}
	return u + sep + "lang=" + url.QueryEscape(lang)
}

// siteTr: the Portuguese for an English text on these pages; anything not listed stays as it is.
func siteTr(lang, en string) string {
	if strings.HasPrefix(lang, "pt") {
		if v, ok := sitePT[en]; ok {
			return v
		}
	}
	return en
}

var sitePT = map[string]string{
	"Request a booking":    "Pedir uma reserva",
	"Thank you":            "Obrigado",
	"We have your request": "Recebemos o seu pedido",
	"reference":            "referência",
	"Your concierge will confirm the details with you": "O seu concierge vai confirmar os detalhes consigo",
	"on":         "pelo",
	"shortly.":   "em breve.",
	"Your price": "O seu preço",
	"We send a secure payment link when we confirm.": "Enviamos um link de pagamento seguro quando confirmarmos.",
	"Back to": "Voltar a",
	"Tell us about your trip. We confirm every booking personally, usually within minutes.": "Fale-nos da sua viagem. Confirmamos cada reserva pessoalmente, normalmente em poucos minutos.",
	"Service":                            "Serviço",
	"Choose a service":                   "Escolha um serviço",
	"from":                               "desde",
	"Pick-up":                            "Recolha",
	"e.g. Lisbon Airport, Terminal 1":    "ex.: Aeroporto de Lisboa, Terminal 1",
	"Drop-off":                           "Destino",
	"Hotel or address":                   "Hotel ou morada",
	"Date":                               "Data",
	"Pick-up time":                       "Hora de recolha",
	"Guests":                             "Passageiros",
	"Your name":                          "O seu nome",
	"Phone (WhatsApp is fine)":           "Telefone (pode ser WhatsApp)",
	"E-mail":                             "E-mail",
	"optional":                           "opcional",
	"Anything else?":                     "Mais alguma coisa?",
	"flight number, child seat, luggage": "número do voo, cadeira de criança, bagagem",
	"Send my request":                    "Enviar o meu pedido",
	"We use your details only to arrange this trip.": "Usamos os seus dados apenas para organizar esta viagem.",
	"Prefer to chat?":        "Prefere conversar?",
	"Message us on WhatsApp": "Envie-nos uma mensagem no WhatsApp",
	"Privacy":                "Privacidade",
	"Contact":                "Contacto",
	// form errors
	"Please tell us your name.": "Diga-nos o seu nome, por favor.",
	"Please give a phone number we can reach you on (WhatsApp is fine).": "Indique um telefone onde o possamos contactar (pode ser WhatsApp).",
	"That e-mail address doesn't look right.":                            "Esse endereço de e-mail não parece correto.",
	"Please give both the pick-up and the drop-off.":                     "Indique o local de recolha e o destino.",
	"Please give the number of guests (1 to 50).":                        "Indique o número de passageiros (1 a 50).",
	"Please choose a service.":                                           "Escolha um serviço, por favor.",
	"Please give the pick-up date and time.":                             "Indique a data e a hora de recolha.",
	"The pick-up time has already passed.":                               "A hora de recolha já passou.",
	"We take bookings up to a year ahead.":                               "Aceitamos reservas até um ano de antecedência.",
	// privacy and contact
	"How %s uses the details you give when you ask for a booking.": "Como a %s usa os dados que nos dá quando pede uma reserva.",
	"What we collect": "O que recolhemos",
	"Your name, phone number, e-mail address if you give one, the pick-up and drop-off places, the date and time, the number of passengers and any notes you add. If you book by WhatsApp or chat, we keep the messages of that conversation.": "O seu nome, telefone, e-mail se o indicar, os locais de recolha e destino, a data e a hora, o número de passageiros e as notas que acrescentar. Se reservar por WhatsApp ou chat, guardamos as mensagens dessa conversa.",
	"Why": "Porquê",
	"To price your trip, confirm it with you, send you a payment link, arrange your driver and look after you during and after the trip. We do not sell your details.": "Para dar preço à sua viagem, confirmá-la consigo, enviar-lhe um link de pagamento, organizar o motorista e acompanhá-lo durante e depois da viagem. Não vendemos os seus dados.",
	"Who sees them": "Quem os vê",
	"The %s team, and the driver given your trip (they see your name, phone number and trip details). Payments are handled by the payment provider named on the payment page; we never see your full card number.": "A equipa da %s e o motorista da sua viagem (vê o seu nome, telefone e os detalhes da viagem). Os pagamentos são tratados pelo prestador indicado na página de pagamento; nunca vemos o número completo do seu cartão.",
	"Your choices": "As suas escolhas",
	"How long we keep them": "Durante quanto tempo os guardamos",
	"Ask %s how long they keep your details.": "Pergunte à %s durante quanto tempo guarda os seus dados.",
	"Your driver's location during the trip:": "A localização do seu motorista durante a viagem:",
	"Chat and WhatsApp messages, after the conversation is closed:": "Mensagens de chat e WhatsApp, depois de a conversa terminar:",
	"Which advert or link brought you to us:": "O anúncio ou ligação que o trouxe até nós:",
	"Bookings, payments and invoices: kept as long as the law requires for accounting.": "Reservas, pagamentos e faturas: guardados pelo tempo que a lei exige para a contabilidade.",
	"days": "dias",
	"kept until you ask us to delete it": "guardado até nos pedir para o apagar",
	"You can ask %s for a copy of your details, to correct them, or to delete them, and you can ask us to stop sending you offers at any time. Use the details on the": "Pode pedir à %s uma cópia dos seus dados, corrigi-los ou apagá-los, e pode pedir-nos a qualquer momento que deixemos de lhe enviar ofertas. Use os contactos da",
	"contact page":             "página de contacto",
	"How to reach %s.":         "Como contactar a %s.",
	"Chat with us on WhatsApp": "Fale connosco no WhatsApp",
	"Phone":                    "Telefone",
	"Address":                  "Morada",
	"Booking":                  "Reserva",
	"Send a request and we will get back to you.": "Envie um pedido e entraremos em contacto consigo.",
}
