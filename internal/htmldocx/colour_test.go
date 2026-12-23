package htmldocx

import (
	"strings"
	"testing"
)

// Colours in the three ways that pages write them.
func TestColour(t *testing.T) {
	for in, want := range map[string]string{
		"#abc": "AABBCC", "#A1B2C3": "A1B2C3", "#12": "", "#zzzzzz": "", "rgb(1, 2, 255)": "0102FF",
		"rgb(1,2)": "", "rgb(1,2,999)": "", "Red": "FF0000", "": "", "url(x)": "", "nosuchcolour": "",
	} {
		if got := colour(in); got != want {
			t.Errorf("colour(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStyleFromCSS(t *testing.T) {
	got := expand(t, `<html><body><h2>Head</h2><p style="font-weight:700;text-decoration:underline">marked</p></body></html>`)
	for _, s := range []string{"Head", "<w:b/>", "<w:u "} {
		if !strings.Contains(got, s) {
			t.Errorf("no %s in %s", s, got)
		}
	}
}
