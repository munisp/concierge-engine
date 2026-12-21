package model

import (
	"net/mail"
	"strings"
	"unicode/utf8"
)

// Stop is an extra stop on the way (DDPortugal "Additional Stops" with "Wait Time").
type Stop struct {
	Address     string `json:"address"`
	WaitMinutes int    `json:"wait_minutes,omitempty"`
}

// CleanDetails trims and checks the booking-detail fields of one item. false = refuse the item.
func (it *ServiceItem) CleanDetails() bool {
	for _, f := range []*string{&it.FlightNumber, &it.ClientReference, &it.ChildSeat, &it.BillingName, &it.BillingEmail, &it.PaymentMethod} {
		*f = strings.Join(strings.Fields(*f), " ")
		if utf8.RuneCountInString(*f) > 120 {
			return false
		}
	}
	it.FlightNumber = strings.ToUpper(strings.ReplaceAll(it.FlightNumber, " ", ""))
	if it.BillingEmail != "" {
		if a, err := mail.ParseAddress(it.BillingEmail); err != nil || a.Address != it.BillingEmail {
			return false
		}
	}
	if len(it.Stops) > 10 {
		return false
	}
	out := it.Stops[:0]
	for _, s := range it.Stops {
		s.Address = strings.Join(strings.Fields(s.Address), " ")
		if s.Address == "" {
			continue
		}
		if utf8.RuneCountInString(s.Address) > 300 || s.WaitMinutes < 0 || s.WaitMinutes > 24*60 {
			return false
		}
		out = append(out, s)
	}
	it.Stops = out
	return true
}
