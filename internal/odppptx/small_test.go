package odppptx

import (
	"math"
	"testing"
)

func TestLengthsAndPictures(t *testing.T) {
	for in, want := range map[string]float64{"72": 72, "72pt": 72, "1in": 72, "2.54cm": 72, "25.4mm": 72, "6pc": 72, "50%": 50, "96px": 72} {
		if got, ok := points(in, 100); !ok || math.Abs(got-want) > 0.1 {
			t.Errorf("%s = %v %v, want %v", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "x", "3furlong"} {
		if _, ok := points(bad, 100); ok {
			t.Errorf("%q was read", bad)
		}
	}
	for head, want := range map[string]string{
		"\x89PNG\r\n": "png", "\xFF\xD8\xFF": "jpeg", "GIF89a": "gif", "BM..": "bmp",
		"0123456789012345678901234567890123456789 EMF.": "emf", "\xD7\xCD\xC6\x9A": "wmf", "text": "",
	} {
		if got := imageKind([]byte(head)); got != want {
			t.Errorf("%q = %s, want %s", head, got, want)
		}
	}
	if or("", "b") != "b" || or("a", "b") != "a" || cellText(nil) != "" {
		t.Error("or")
	}
}

// A setting is taken from the nearest style that has it.
func TestChainNode(t *testing.T) {
	found := &nd{name: "tab"}
	c := chain{{}, {kids: []*nd{{name: "style:paragraph-properties", kids: []*nd{found}}}}}
	if c.node("style:paragraph-properties", "style:tab") != found {
		t.Error("not found")
	}
	if c.node("style:text-properties", "style:tab") != nil {
		t.Error("found in the wrong set")
	}
}
