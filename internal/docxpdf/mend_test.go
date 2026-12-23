package docxpdf

import (
	"testing"

	"github.com/h0rn3t/docx2pdf/document/fonts"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// VIỆT must keep the hat of its Ệ: the letter stands as high as Ê, not as Ẹ.
func TestMend(t *testing.T) {
	for _, bold := range []bool{false, true} {
		all, err := sfnt.Parse(mend(fonts.Bytes(fonts.Carlito, bold, false)))
		if err != nil {
			t.Fatal(err)
		}
		var b sfnt.Buffer
		box := func(r rune) fixed.Rectangle26_6 {
			n, err := all.GlyphIndex(&b, r)
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := all.GlyphBounds(&b, n, fixed.I(1000), font.HintingNone)
			if err != nil {
				t.Fatal(err)
			}
			return got
		}
		for _, l := range [][3]rune{{'Ậ', 'Â', 'Ạ'}, {'Ộ', 'Ô', 'Ọ'}, {'Ệ', 'Ê', 'Ẹ'}} {
			if got := box(l[0]); got.Min.Y != box(l[1]).Min.Y || got.Max.Y != box(l[2]).Max.Y {
				t.Errorf("bold %v: %c goes from %v to %v", bold, l[0], got.Min.Y, got.Max.Y)
			}
		}
	}
	for _, junk := range []string{"", "OTTO", "\x00\x01\x00\x00\xff\xff"} {
		if string(mend([]byte(junk))) != junk {
			t.Error("changed what is no font")
		}
	}
}
