package domain

import "testing"

// QA BUG-04: how public-form names are compared with the client on file.
func TestSameName(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"Inês Carvalho", "ines carvalho", true},
		{"Inês Carvalho", "Ines", true},
		{"Ada Okafor", "ADA", true},
		{"Ada Okafor", "", true},
		{"", "Bola Ade", true},
		{"Ada Okafor", "Inês Carvalho", false},
		{"Ada Okafor", "Ada Smith", false},
		{"Jean-Luc Picard", "jean luc", true},
	} {
		if got := SameName(c.a, c.b); got != c.want {
			t.Errorf("SameName(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
