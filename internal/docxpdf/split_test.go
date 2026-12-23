package docxpdf

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// A paragraph whose lines are each most of a page high breaks between them, so
// widow control does not push them off the paper. So do .doc files of one
// scanned page to a line.
func TestTallLinesBreakAtPageTop(t *testing.T) {
	line := `<w:r><w:rPr><w:sz w:val="800"/></w:rPr><w:t>A</w:t></w:r>`
	br := `<w:r><w:br/></w:r>`
	for lines, body := range map[int]string{
		5: `<w:p>` + line + `</w:p><w:p>` + line + br + line + br + line + br + line + `</w:p>`,
		2: `<w:p>` + line + br + line + `</w:p>`,
		3: `<w:p>` + line + br + line + br + line + `</w:p>`,
		4: `<w:p><w:pPr><w:keepLines/></w:pPr>` + line + br + line + br + line + br + line + `</w:p>`,
	} {
		var d ooxml.Docx
		d.Body.WriteString(body)
		docx, err := d.Bytes(nil)
		if err != nil {
			t.Fatal(err)
		}
		pdf, err := Convert(context.Background(), docx)
		if err != nil {
			t.Fatal(err)
		}
		if got := countPages(pdf); got != lines {
			t.Errorf("%d tall lines on %d pages", lines, got)
		}
	}
}

// A picture counts at its own height when lines are fitted to a page: only the
// leading of a line may hang past the margin.
func TestPagePicturesEachTakeAPage(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	var d ooxml.Docx
	rid := d.Picture("p.png", picture.Bytes())
	one := `<w:r><w:drawing><wp:inline><wp:extent cx="5000000" cy="8000000"/><wp:docPr id="1" name="p"/><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:blipFill><a:blip r:embed="` + rid + `"/></pic:blipFill><pic:spPr/></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`
	d.Body.WriteString(`<w:p><w:pPr><w:spacing w:line="276" w:lineRule="auto"/></w:pPr>` + one + one + one + `</w:p>`)
	docx, err := d.Bytes(nil)
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := Convert(context.Background(), docx)
	if err != nil {
		t.Fatal(err)
	}
	if got := countPages(pdf); got != 3 {
		t.Errorf("3 pictures of a page each on %d pages", got)
	}
}
