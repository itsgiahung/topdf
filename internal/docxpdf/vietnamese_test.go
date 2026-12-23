package docxpdf

import (
	"bytes"
	"context"
	"testing"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// Text typed in the fonts from before Unicode gives the same PDF as Unicode text,
// also without those fonts.
func TestOldVietnameseFonts(t *testing.T) {
	pdf := func(font, text string) []byte {
		var d ooxml.Docx
		d.Body.WriteString(`<w:p><w:r><w:rPr><w:rFonts w:ascii="` + font + `" w:hAnsi="` + font + `"/></w:rPr><w:t xml:space="preserve">` + text + `</w:t></w:r></w:p>`)
		data, err := d.Bytes(nil)
		if err != nil {
			t.Fatal(err)
		}
		if data, err = Convert(context.Background(), data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	// Unicode text under an old name, as many templates have it, stays.
	if !bytes.Equal(pdf(".VnArial", "Có là và người"), pdf(".VnNone", "Có là và người")) {
		t.Error("Unicode text was changed")
	}
	const small = "aáàảãạ ăắằẳẵặ âấầẩẫậ eéèẻẽẹ êếềểễệ iíìỉĩị oóòỏõọ ôốồổỗộ ơớờởỡợ uúùủũụ ưứừửữự yýỳỷỹỵ đ"
	const capitals = "AÁÀẢÃẠ ĂẮẰẲẴẶ ÂẤẦẨẪẬ EÉÈẺẼẸ ÊẾỀỂỄỆ IÍÌỈĨỊ OÓÒỎÕỌ ÔỐỒỔỖỘ ƠỚỜỞỠỢ UÚÙỦŨỤ ƯỨỪỬỮỰ YÝỲỶỸỴ Đ"
	const tcvn3 = "a\u00b8\u00b5\u00b6\u00b7\u00b9 \u00a8\u00be\u00bb\u00bc\u00bd\u00c6 \u00a9\u00ca\u00c7\u00c8\u00c9\u00cb e\u00d0\u00cc\u00ce\u00cf\u00d1 \u00aa\u00d5\u00d2\u00d3\u00d4\u00d6 i\u00dd\u00d7\u00d8\u00dc\u00de o\u00e3\u00df\u00e1\u00e2\u00e4 \u00ab\u00e8\u00e5\u00e6\u00e7\u00e9 \u00ac\u00ed\u00ea\u00eb\u00ec\u00ee u\u00f3\u00ef\u00f1\u00f2\u00f4 \u00ad\u00f8\u00f5\u00f6\u00f7\u00f9 y\u00fd\u00fa\u00fb\u00fc\u00fe \u00ae"
	for _, c := range []struct{ font, text, like, want string }{
		{".VnTime", tcvn3, "Times New Roman", small},
		{".VnTime", "C\u00e4", "Times New Roman", "Cọ"},
		{".VnArialH", tcvn3, "Arial", capitals},
		{"VNI-Times", "aaùaøaûaõaï aêaéaèaúaüaë aâaáaàaåaãaä eeùeøeûeõeï eâeáeàeåeãeä iíìæóò ooùoøoûoõoï oâoáoàoåoãoä ôôùôøôûôõôï uuùuøuûuõuï ööùöøöûöõöï yyùyøyûyõî ñ", "Times New Roman", small},
		{"VNI-Helve", "AAÙAØAÛAÕAÏ AÊAÉAÈAÚAÜAË AÂAÁAÀAÅAÃAÄ EEÙEØEÛEÕEÏ EÂEÁEÀEÅEÃEÄ IÍÌÆÓÒ OOÙOØOÛOÕOÏ OÂOÁOÀOÅOÃOÄ ÔÔÙÔØÔÛÔÕÔÏ UUÙUØUÛUÕUÏ ÖÖÙÖØÖÛÖÕÖÏ YYÙYØYÛYÕÎ Ñ", "Arial", capitals},
	} {
		if !bytes.Equal(pdf(c.font, c.text), pdf(c.like, c.want)) {
			t.Errorf("%s: not the PDF of the same text in %s", c.font, c.like)
		}
	}
}

func TestOldVietnameseChart(t *testing.T) {
	pdf := func(font, title, label string) []byte {
		var d ooxml.Docx
		id := d.Chart([]byte(`<c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><c:chart><c:title><c:tx><c:rich><a:bodyPr/><a:p><a:r><a:rPr><a:latin typeface="` + font + `"/></a:rPr><a:t>` + title + `</a:t></a:r></a:p></c:rich></c:tx></c:title><c:plotArea><c:barChart><c:barDir val="col"/><c:ser><c:idx val="0"/><c:order val="0"/><c:cat><c:strRef><c:strCache><c:ptCount val="1"/><c:pt idx="0"><c:v>` + label + `</c:v></c:pt></c:strCache></c:strRef></c:cat><c:val><c:numRef><c:numCache><c:ptCount val="1"/><c:pt idx="0"><c:v>5</c:v></c:pt></c:numCache></c:numRef></c:val></c:ser><c:axId val="1"/><c:axId val="2"/></c:barChart><c:catAx><c:axId val="1"/><c:crossAx val="2"/></c:catAx><c:valAx><c:axId val="2"/><c:crossAx val="1"/></c:valAx></c:plotArea></c:chart></c:chartSpace>`))
		d.Body.WriteString(`<w:p><w:r><w:drawing><wp:inline><wp:extent cx="4000000" cy="3000000"/><wp:docPr id="1" name="c"/><a:graphic xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart r:id="` + id + `"/></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`)
		data, err := d.Bytes(nil)
		if err != nil {
			t.Fatal(err)
		}
		if data, err = Convert(context.Background(), data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	want := pdf("Times New Roman", "Lương &amp; thưởng", "Mười")
	if bytes.Equal(want, pdf("Times New Roman", "Lương &amp; thưởng", "Năm")) {
		t.Fatal("the chart is not drawn")
	}
	if !bytes.Equal(want, pdf(".VnTime", "L\u00ad\u00acng &amp; th\u00ad\u00ebng", "M\u00ad\u00eai")) {
		t.Error("not the PDF of the same chart in Unicode")
	}
}
