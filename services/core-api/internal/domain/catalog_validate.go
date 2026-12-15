package domain

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// Catalog limits. The vertical stays a free label (the console lets an
// operator type one, e.g. "ground", "chauffeur", "CHAUFFEUR_POINT_TO_POINT"),
// so only its shape is checked.
const (
	MaxCatalogNameLen     = 120
	MaxCatalogVerticalLen = 40
)

var verticalShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _-]*$`)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", httpx.ErrValidation, fmt.Sprintf(format, a...))
}

// CleanCatalogName trims and checks a service name.
func CleanCatalogName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" {
		return "", invalid("name is required")
	}
	if utf8.RuneCountInString(n) > MaxCatalogNameLen {
		return "", invalid("name is longer than %d characters", MaxCatalogNameLen)
	}
	return n, nil
}

// CleanCatalogVertical trims and checks a service type label.
func CleanCatalogVertical(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", invalid("vertical is required")
	}
	if len(v) > MaxCatalogVerticalLen || !verticalShape.MatchString(v) {
		return "", invalid("vertical must be up to %d letters, digits, spaces, '-' or '_'", MaxCatalogVerticalLen)
	}
	return v, nil
}

// CleanCatalogCurrency upper-cases and checks a price currency (ISO-4217).
func CleanCatalogCurrency(c string) (string, error) {
	c = strings.ToUpper(strings.TrimSpace(c))
	if c == "" {
		return "", invalid("currency is required")
	}
	if !IsISOCurrency(c) {
		return "", invalid("currency %q is not an ISO-4217 code", c)
	}
	return c, nil
}

// CheckCatalogPrice refuses negative amounts.
func CheckCatalogPrice(field string, minor int64) error {
	if minor < 0 {
		return invalid("%s cannot be negative", field)
	}
	return nil
}

// validateCatalogService cleans and checks a service before it is stored.
func validateCatalogService(c *model.CatalogService) error {
	var err error
	if c.Name, err = CleanCatalogName(c.Name); err != nil {
		return err
	}
	if c.Vertical, err = CleanCatalogVertical(c.Vertical); err != nil {
		return err
	}
	if c.Currency, err = CleanCatalogCurrency(c.Currency); err != nil {
		return err
	}
	for f, v := range map[string]int64{"base_minor": c.BaseMinor, "per_km_minor": c.PerKMMinor, "per_hour_minor": c.PerHourMinor} {
		if err := CheckCatalogPrice(f, v); err != nil {
			return err
		}
	}
	return nil
}
