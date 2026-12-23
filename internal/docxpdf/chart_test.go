package docxpdf

import (
	"bytes"
	"compress/zlib"
	"context"
	"io"
	"regexp"
	"strconv"
	"testing"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// Labels set at 45 degrees are all drawn, at that angle, not thinned out.
func TestTurnedChartLabels(t *testing.T) {
	const n = 20
	points := ""
	for i := range n {
		at := strconv.Itoa(i)
		points += `<c:pt idx="` + at + `"><c:v>Slovak Republic ` + at + `</c:v></c:pt>`
	}
	var d ooxml.Docx
	id := d.Chart([]byte(`<c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><c:chart><c:plotArea><c:barChart><c:barDir val="col"/><c:ser><c:idx val="0"/><c:order val="0"/><c:cat><c:strRef><c:strCache><c:ptCount val="20"/>` + points + `</c:strCache></c:strRef></c:cat><c:val><c:numRef><c:numCache><c:ptCount val="1"/><c:pt idx="0"><c:v>5</c:v></c:pt></c:numCache></c:numRef></c:val></c:ser><c:axId val="1"/><c:axId val="2"/></c:barChart><c:catAx><c:axId val="1"/><c:txPr><a:bodyPr rot="-2700000"/></c:txPr><c:crossAx val="2"/></c:catAx><c:valAx><c:axId val="2"/><c:crossAx val="1"/></c:valAx></c:plotArea></c:chart></c:chartSpace>`))
	d.Body.WriteString(`<w:p><w:r><w:drawing><wp:inline><wp:extent cx="5400000" cy="3600000"/><wp:docPr id="1" name="c"/><a:graphic xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart r:id="` + id + `"/></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`)
	data, err := d.Bytes(nil)
	if err != nil {
		t.Fatal(err)
	}
	if data, err = Convert(context.Background(), data); err != nil {
		t.Fatal(err)
	}
	// Text matrices turned by 45 degrees, in every compressed stream.
	turned := regexp.MustCompile(`0\.707\d* 0\.707\d* -0\.707\d* 0\.707\d* \S+ \S+ Tm`)
	drawn := 0
	for _, part := range bytes.Split(data, []byte("stream\n")) {
		if z, err := zlib.NewReader(bytes.NewReader(part)); err == nil {
			plain, _ := io.ReadAll(z)
			drawn += len(turned.FindAll(plain, -1))
		}
	}
	if drawn != n {
		t.Errorf("%d turned labels, want %d", drawn, n)
	}
}
