package msxls

import (
	"strings"
	"testing"
	"unicode/utf16"

	"golang.org/x/text/encoding/charmap"
)

func TestSmallHelpers(t *testing.T) {
	if errorName(-5) != "#VALUE!" {
		t.Error(errorName(-5))
	}
	for n, name := range errorNames {
		if errorName(n) != name {
			t.Error(n, name)
		}
	}
	outer := rect{100, 100, 300, 500}
	if got := (rect{0, 0, 5, 5}).inside(outer, rect{0, 0, 10, 10}); got != (rect{100, 100, 200, 300}) {
		t.Error(got)
	}
	if got := (rect{3, 3, 4, 4}).inside(outer, rect{}); got != (rect{100, 100, 100, 100}) {
		t.Error(got)
	}
	b := &book{biff: 80, fonts: []font{{name: "Arial", height: 200, weight: 700, options: 2, underline: 1}}}
	runs := b.runs([]byte{2, 0, 0, 0, 0, 0, 3, 0, 0, 0}, 0)
	if len(runs) != 2 || runs[1] != (run{3, 0}) {
		t.Error(runs)
	}
	b.biff = 50
	if old := b.runs([]byte{1, 2, 0}, 0); len(old) != 1 || old[0] != (run{2, 0}) {
		t.Error(old)
	}
	if b.words(object{}) != "" {
		t.Error("words of nothing")
	}
	got := b.words(object{text: utf16.Encode([]rune("ab<\ncd")), align: 2<<1 | 1<<4, runs: []run{{3, 0}, {9, 0}}})
	for _, s := range []string{`algn="ctr"`, `anchor="t"`, `ab&lt;`, `>cd<`, `typeface="Arial"`, `b="1"`, `i="1"`, `u="sng"`, `sz="1000"`} {
		if !strings.Contains(got, s) {
			t.Errorf("no %s in %s", s, got)
		}
	}
}

// A cell of more than one look is written run by run.
func TestRichText(t *testing.T) {
	b := &book{fonts: []font{{name: "Arial", height: 200}, {name: "Courier", height: 240}}, xfs: []xf{{font: 1}}}
	got := b.rich(cell{text: "abcdef", runs: []run{{2, 0}, {4, 9}, {99, 1}}})
	for _, s := range []string{">ab<", ">cd<", ">ef<", "Courier", "Arial"} {
		if !strings.Contains(got, s) {
			t.Errorf("no %s in %s", s, got)
		}
	}
	for _, plain := range []cell{{text: "x<"}, {text: "", runs: []run{{5, 0}}}} {
		if got := b.rich(plain); !strings.HasPrefix(got, "<t ") {
			t.Error(got)
		}
	}
	if b.decode([]byte{'a', 0xE9}) != "aé" || b.decode(nil) != "" {
		t.Error("decode")
	}
}

func TestDecodeCodePage(t *testing.T) {
	b := &book{enc: charmap.Windows1258}
	if got := b.decode([]byte{'a', 0xF0}); got != "ađ" {
		t.Error(got)
	}
}
