package ooxml

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestHostileXML(t *testing.T) {
	for name, text := range map[string]string{
		"one huge tag":  `<a ` + strings.Repeat("b ", 16<<20) + `/>`,
		"cut text":      `<a>` + strings.Repeat("xxxxxxxxxx<!---->", 400_000) + `</a>`,
		"many attrs":    `<a>` + strings.Repeat(`<b `+strings.Repeat("c ", 1000)+`/>`, 40_000) + `</a>`,
		"never an end":  `<a b="` + strings.Repeat("x", 16<<20),
		"broken at end": `<a><b></a`,
	} {
		start := time.Now()
		n, err := pack(t, map[string]string{"x.xml": text}).XML("x.xml")
		if name == "cut text" {
			if err != nil || len(n.Text) != 4_000_000 {
				t.Errorf("%s: %v", name, err)
			}
		} else if !errors.Is(err, ErrTooBig) && !errors.Is(err, ErrBroken) {
			t.Errorf("%s: %v", name, err)
		}
		if d := time.Since(start); d > 20*time.Second { // 3 on a desktop, 6 on GitHub
			t.Errorf("%s took %v", name, d)
		}
	}
}
