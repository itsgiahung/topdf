package xlsxdocx

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestEscapesAndFormattedColumns(t *testing.T) {
	for in, want := range map[string]string{"a_x000A_b": "a\nb", "_x0041_": "A", "_x0001_z": "z", "_xZZZZ_": "_xZZZZ_", "plain": "plain"} {
		if got := unescape(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
	// Columns formatted alike far past the text are not part of the print.
	look := map[int]uint64{3: 1, 4: 2}
	for i := 5; i <= 30; i++ {
		look[i] = 7
	}
	if got := formatted(2, 30, 10, look); got != 4 {
		t.Error(got)
	}
}

// The pictures that &G puts in a header or a footer are drawn on the page.
func TestHeaderPictures(t *testing.T) {
	var picture bytes.Buffer
	png.Encode(&picture, image.NewGray(image.Rect(0, 0, 4, 4)))
	sheet := `<sheetData><row r="1"><c r="A1" t="str"><v>x</v></c></row></sheetData>` +
		`<headerFooter><oddHeader>&amp;L&amp;G</oddHeader><oddFooter>&amp;R&amp;G</oddFooter></headerFooter><legacyDrawingHF r:id="h1"/>`
	got := one(t, sheet, parts{
		"xl/worksheets/_rels/s1.xml.rels": `<Relationships><Relationship Id="h1" Type="x/vmlDrawing" Target="../drawings/vml.vml"/></Relationships>`,
		"xl/drawings/vml.vml":             `<xml xmlns:v="v" xmlns:o="o"><v:shape id="LH" style="width:40pt;height:20pt"><v:imagedata o:relid="i1"/></v:shape><v:shape id="RF" style="width:30pt;height:15pt"><v:imagedata o:relid="i1"/></v:shape></xml>`,
		"xl/drawings/_rels/vml.vml.rels":  `<Relationships><Relationship Id="i1" Type="x/image" Target="../media/p.png"/></Relationships>`,
		"xl/media/p.png":                  picture.String(),
	})
	if n := strings.Count(got, "<a:blip "); n != 2 {
		t.Errorf("%d pictures", n)
	}
}

func TestPadWithZeros(t *testing.T) {
	if got := pad0("7", 3, nil); got != "007" {
		t.Error(got)
	}
}
