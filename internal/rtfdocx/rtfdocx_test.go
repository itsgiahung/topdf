package rtfdocx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

// convert makes a .docx out of RTF written in the test.
func convert(t *testing.T, rtf string) []byte {
	t.Helper()
	out, err := ToDocx([]byte(rtf))
	if err != nil {
		t.Fatalf("ToDocx(%q): %v", rtf, err)
	}
	if len(out) == 0 {
		t.Fatalf("ToDocx(%q) gave nothing", rtf)
	}
	return out
}

// part gives one part of a .docx, or "" when it is not there.
func part(t *testing.T, docx []byte, name string) string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatalf("the result is not a zip: %v", err)
	}
	for _, f := range r.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		defer rc.Close()
		b, err := io.ReadAll(rc)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return string(b)
	}
	return ""
}

// partWith gives the name of the part that holds a piece of text.
func partWith(t *testing.T, docx []byte, sub string) string {
	t.Helper()
	r, _ := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	for _, f := range r.File {
		if strings.HasSuffix(f.Name, ".xml") && part(t, docx, f.Name) != "" && strings.Contains(part(t, docx, f.Name), sub) {
			return f.Name
		}
	}
	return ""
}

// body is the main part of the result.
func body(t *testing.T, docx []byte) string {
	t.Helper()
	s := part(t, docx, "word/document.xml")
	if s == "" {
		t.Fatal("no word/document.xml")
	}
	return s
}

// letters is the text a reader sees, tabs counted as one.
func letters(t *testing.T, docx []byte) string {
	t.Helper()
	return textOf(t, body(t, docx))
}

func textOf(t *testing.T, s string) string {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(s))
	var b strings.Builder
	depth := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("the result does not parse: %v", err)
		}
		switch x := tok.(type) {
		case xml.StartElement:
			switch x.Name.Local {
			case "t":
				depth++
			case "tab":
				b.WriteString("\t")
			case "br":
				b.WriteString("\n")
			}
		case xml.EndElement:
			if x.Name.Local == "t" && depth > 0 {
				depth--
			}
		case xml.CharData:
			if depth > 0 {
				b.Write(x)
			}
		}
	}
	return b.String()
}

func want(t *testing.T, got, sub string) {
	t.Helper()
	if !strings.Contains(got, sub) {
		t.Errorf("missing %q in\n%s", sub, got)
	}
}

func wantNot(t *testing.T, got, sub string) {
	t.Helper()
	if strings.Contains(got, sub) {
		t.Errorf("%q should not be there in\n%s", sub, got)
	}
}

func TestLetters(t *testing.T) {
	// \uc1 is the default: one fallback character follows \u.
	got := letters(t, convert(t, `{\rtf1\ansi\ansicpg1252{\fonttbl{\f0\fnil Arial;}}\f0\fs24 Hi\u233? there\par}`))
	if got != "Hi\u00e9 there" {
		t.Errorf("got %q", got)
	}
	// \uc2 drops two fallbacks.
	got = letters(t, convert(t, `{\rtf1\ansi\ansicpg1252\uc2\u233\'3f x\par}`))
	if got != "\u00e9x" {
		t.Errorf("got %q", got)
	}
	// Negative numbers are the same code point above 32767: -3913 is 0xF0B7.
	got = letters(t, convert(t, `{\rtf1\ansi\ansicpg1252\u-3913? end\par}`))
	if got != "\u2022 end" {
		t.Errorf("got %q", got)
	}
	// A symbol font keeps its marks in the private use area, where the renderer
	// knows them.
	got = letters(t, convert(t, `{\rtf1\ansi\ansicpg1252{\fonttbl{\f0\fnil\fcharset2 Symbol;}}\f0\u-3913?\par}`))
	if got != "\uf0b7" {
		t.Errorf("got %q", got)
	}
	// A surrogate pair makes one letter: 0xD83D 0xDE00 is 0x1F600.
	got = letters(t, convert(t, `{\rtf1\ansi\ansicpg1252\u-10179?\u-8704?\par}`))
	if got != "\U0001F600" {
		t.Errorf("got %q", got)
	}
}

func TestCodePages(t *testing.T) {
	// Code page 1251: 0xC0 is U+0410.
	got := letters(t, convert(t, `{\rtf1\ansi\ansicpg1251\'c0\'c1\par}`))
	if got != "\u0410\u0411" {
		t.Errorf("got %q", got)
	}
	// Code page 1258 writes Vietnamese as a letter plus a combining mark.
	// 0xEA is U+00EA and 0xEC is U+0301, which together are U+1EBF.
	got = letters(t, convert(t, `{\rtf1\ansi\ansicpg1258\'ea\'ec\par}`))
	if got != "\u1ebf" {
		t.Errorf("got %q, want the letters joined", got)
	}
	// A font's charset wins over \ansicpg.
	got = letters(t, convert(t, `{\rtf1\ansi\ansicpg1252{\fonttbl{\f0\fnil\fcharset204 Cyr;}}\f0\'c0\par}`))
	if got != "\u0410" {
		t.Errorf("got %q", got)
	}
	// Code page 932 is two-byte.
	got = letters(t, convert(t, `{\rtf1\ansi\ansicpg932\'82\'a0\par}`))
	if got != "\u3042" {
		t.Errorf("got %q", got)
	}
}

func TestCharLook(t *testing.T) {
	got := body(t, convert(t, `{\rtf1\ansi{\fonttbl{\f0\fnil Arial;}}{\colortbl;\red255\green0\blue0;}`+
		`\f0\fs28\b\i\strike\ul\cf1\highlight2 X\par}`))
	want(t, got, `<w:rFonts w:ascii="Arial" w:hAnsi="Arial" w:cs="Arial"`)
	want(t, got, `<w:b/>`)
	want(t, got, `<w:i/>`)
	want(t, got, `<w:strike/>`)
	want(t, got, `<w:u w:val="single"/>`)
	want(t, got, `<w:sz w:val="28"/>`)
	want(t, got, `<w:color w:val="FF0000"/>`)
	// The colour table has only one entry, so \highlight2 is not a colour.
	wantNot(t, got, `w:fill`)

	// \uldb is a double underline, \fs16 an eight point letter.
	got = body(t, convert(t, `{\rtf1\ansi\uldb\fs16\super Y\par}`))
	want(t, got, `<w:u w:val="double"/>`)
	want(t, got, `<w:sz w:val="16"/>`)
	want(t, got, `<w:vertAlign w:val="superscript"/>`)

	// \plain puts every look back.
	got = body(t, convert(t, `{\rtf1\ansi\uldb\fs16\plain\fs24 Z\par}`))
	wantNot(t, got, `<w:u `)
	want(t, got, `<w:sz w:val="24"/>`)
}

func TestParagraphLook(t *testing.T) {
	got := body(t, convert(t, `{\rtf1\ansi\pard\qc\li720\ri360\fi-180\sb120\sa240\sl480\slmult1\keepn A\par}`))
	want(t, got, `<w:jc w:val="center"/>`)
	want(t, got, `<w:ind w:left="720" w:right="360" w:hanging="180"/>`)
	want(t, got, `<w:spacing w:before="120" w:after="240" w:line="480" w:lineRule="auto"/>`)
	want(t, got, `<w:keepNext/>`)

	// A positive first-line indent is not a hanging one.
	got = body(t, convert(t, `{\rtf1\ansi\pard\fi360 A\par}`))
	want(t, got, `w:firstLine="360"`)

	// An exact line height.
	got = body(t, convert(t, `{\rtf1\ansi\pard\sl-300 A\par}`))
	want(t, got, `w:line="300" w:lineRule="exact"`)

	// A tab stop with a dotted leader.
	got = body(t, convert(t, `{\rtf1\ansi\pard\tqr\tldot\tx1440 A\par}`))
	want(t, got, `<w:tab w:val="right" w:pos="1440" w:leader="dot"/>`)

	// A border under the paragraph and shading behind it.
	got = body(t, convert(t, `{\rtf1\ansi{\colortbl;\red0\green255\blue0;}\pard\brdrb\brdrs\brdrw10\brdrcf1\cbpat1 A\par}`))
	want(t, got, `<w:bottom w:val="single" w:sz="4" w:color="00FF00"/>`)
	want(t, got, `<w:shd w:val="clear" w:color="auto" w:fill="00FF00"/>`)
}

func TestTables(t *testing.T) {
	got := body(t, convert(t, `{\rtf1\ansi\pard\trowd\cellx1000\cellx2500 A\cell B\cell\row\pard after\par}`))
	want(t, got, `<w:tblGrid><w:gridCol w:w="1000"/><w:gridCol w:w="1500"/></w:tblGrid>`)
	want(t, got, `<w:tcW w:w="1000" w:type="dxa"/>`)
	want(t, got, `<w:tcW w:w="1500" w:type="dxa"/>`)
	if n := strings.Count(got, "<w:tc>"); n != 2 {
		t.Errorf("%d cells, want 2", n)
	}
	// The text after the row is not in the table.
	want(t, got, "</w:tbl><w:p>")

	// The first cell of a merge spans both columns and the second is gone.
	got = body(t, convert(t, `{\rtf1\ansi\pard\trowd\clmgf\cellx1000\clmrg\cellx2000 A\cell\cell\row}`))
	want(t, got, `<w:gridSpan w:val="2"/>`)
	if n := strings.Count(got, "<w:tc>"); n != 1 {
		t.Errorf("%d cells, want 1", n)
	}

	// \clvmgf and \clvmrg join rows.
	got = body(t, convert(t, `{\rtf1\ansi\pard\trowd\clvmgf\cellx1000 A\cell\row\trowd\clvmrg\cellx1000 B\cell\row}`))
	want(t, got, `<w:vMerge w:val="restart"/>`)
	want(t, got, `<w:vMerge/>`)

	// Cell borders, shading and height.
	got = body(t, convert(t, `{\rtf1\ansi{\colortbl;\red255\green255\blue0;}\pard\trowd\trrh-400`+
		`\clbrdrt\brdrs\brdrw20\clcbpat1\clvertalc\cellx1000 A\cell\row}`))
	want(t, got, `<w:top w:val="single" w:sz="8"/>`)
	want(t, got, `w:fill="FFFF00"`)
	want(t, got, `<w:vAlign w:val="center"/>`)
	want(t, got, `<w:trHeight w:val="400" w:hRule="exact"/>`)
}

func TestSectionsAndEdges(t *testing.T) {
	got := body(t, convert(t, `{\rtf1\ansi\paperw11906\paperh16838\margl1000\margr2000\margt3000\margb4000\pard A\par}`))
	want(t, got, `<w:pgSz w:w="11906" w:h="16838"/>`)
	want(t, got, `<w:pgMar w:top="3000" w:right="2000" w:bottom="4000" w:left="1000"`)

	// Landscape turns the paper round.
	got = body(t, convert(t, `{\rtf1\ansi\paperw11906\paperh16838\landscape\pard A\par}`))
	want(t, got, `<w:pgSz w:w="16838" w:h="11906"/>`)

	// A header and a footer of the document.
	docx := convert(t, `{\rtf1\ansi{\header\pard\plain head text\par}{\footer\pard\plain foot text\par}\pard body\par}`)
	got = body(t, docx)
	want(t, got, `<w:headerReference w:type="default"`)
	want(t, got, `<w:footerReference w:type="default"`)
	want(t, partWith(t, docx, "head text"), "header")
	want(t, partWith(t, docx, "foot text"), "footer")

	// The first page may have its own header.
	got = body(t, convert(t, `{\rtf1\ansi\titlepg{\headerf\pard\plain first\par}{\header\pard\plain rest\par}\pard body\par}`))
	want(t, got, `<w:titlePg/>`)
	want(t, got, `<w:headerReference w:type="first"`)
	want(t, got, `<w:headerReference w:type="default"`)

	// Two columns.
	got = body(t, convert(t, `{\rtf1\ansi\cols2\colsx720\pard A\par}`))
	want(t, got, `<w:cols w:num="2" w:space="720"/>`)
}

func TestFields(t *testing.T) {
	// PAGE is left for the reader to fill in.
	got := body(t, convert(t, `{\rtf1\ansi before {\field{\*\fldinst { PAGE }}{\*\fldrslt 7}} after\par}`))
	want(t, got, `<w:fldSimple w:instr=" PAGE ">`)
	want(t, got, `>7</w:t>`)
	if n := strings.Count(got, "fldSimple"); n != 2 {
		t.Errorf("%d field tags, want the two of one field", n)
	}

	// Another field only shows its result, and its instruction is never text.
	docx := convert(t, `{\rtf1\ansi {\field{\*\fldinst HYPERLINK "http://example.com/x"}{\*\fldrslt click}} here\par}`)
	got = body(t, docx)
	wantNot(t, got, "fldSimple")
	wantNot(t, got, "example.com")
	if s := letters(t, docx); s != "click here" {
		t.Errorf("got %q", s)
	}

	// \chpgn is the same as a PAGE field.
	got = body(t, convert(t, `{\rtf1\ansi page \chpgn\par}`))
	want(t, got, `<w:fldSimple w:instr=" PAGE ">`)
}

func TestListText(t *testing.T) {
	got := letters(t, convert(t, `{\rtf1\ansi\pard{\listtext\pard\plain 1.\tab}\pard\fi-283\li709 item\par}`))
	if got != "1.\titem" {
		t.Errorf("got %q", got)
	}
	got = letters(t, convert(t, `{\rtf1\ansi\pard{\pntext\u8226?\tab}\pard bullet\par}`))
	if got != "\u2022\tbullet" {
		t.Errorf("got %q", got)
	}
}

func TestPictures(t *testing.T) {
	png := "89504e470d0a1a0a0000000d49484452"
	docx := convert(t, `{\rtf1\ansi\pard{\pict\pngblip\picwgoal1440\pichgoal720 `+png+`}\par}`)
	got := body(t, docx)
	want(t, got, `<wp:extent cx="914400" cy="457200"/>`)
	want(t, got, "<pic:pic>")
	want(t, got, `r:embed="rId`)
	if !strings.HasPrefix(part(t, docx, "word/media/image1.png"), "\x89PNG") {
		t.Error("the picture is not stored as a png")
	}

	// A scale of 50 percent halves both sides; 1440 twips of 635 EMU is 914400.
	got = body(t, convert(t, `{\rtf1\ansi\pard{\pict\pngblip\picwgoal1440\pichgoal1440\picscalex50\picscaley50 `+png+`}\par}`))
	want(t, got, `<wp:extent cx="457200" cy="457200"/>`)

	// A crop is a share of the whole picture, in thousandths of a percent.
	got = body(t, convert(t, `{\rtf1\ansi\pard{\pict\pngblip\picwgoal1000\pichgoal1000\piccropl100 `+png+`}\par}`))
	want(t, got, `<a:srcRect l="10000" t="0" r="0" b="0"/>`)

	// A broken picture is dropped and the rest still prints.
	got = body(t, convert(t, `{\rtf1\ansi\pard{\pict\pngblip\picwgoal10\pichgoal10 00112233}still here\par}`))
	want(t, got, "still here")
	wantNot(t, got, "<wp:inline")
}

func TestBinAndSymbols(t *testing.T) {
	// \bin3 hides the three bytes after it.
	if got := letters(t, convert(t, `{\rtf1\ansi X\bin3abc Y\par}`)); got != "X Y" {
		t.Errorf("got %q", got)
	}
	// Braces and backslashes are letters when they are escaped.
	if got := letters(t, convert(t, `{\rtf1\ansi a\\b\{c\}d\par}`)); got != "a\\b{c}d" {
		t.Errorf("got %q", got)
	}
	// The short words for marks that RTF has no letter for.
	if got := letters(t, convert(t, `{\rtf1\ansi a\tab b\line c\emdash d\endash e\par}`)); got != "a\tb\nc\u2014d\u2013e" {
		t.Errorf("got %q", got)
	}
}

func TestPlainFiles(t *testing.T) {
	// Nothing at all makes an empty document, not an error.
	if _, err := ToDocx([]byte(`{\rtf1\ansi}`)); err != nil {
		t.Fatalf("an empty document failed: %v", err)
	}
	// A file that is not RTF is a broken file.
	if _, err := ToDocx([]byte("hello")); err == nil {
		t.Fatal("text that is not RTF was accepted")
	}
	// A file that was cut short prints as far as it goes.
	if got := letters(t, convert(t, `{\rtf1\ansi {\b x}y`)); got != "xy" {
		t.Errorf("got %q", got)
	}
}

func TestStylesFillIn(t *testing.T) {
	// The style sheet gives the size; the text does not repeat it.
	got := body(t, convert(t, `{\rtf1\ansi{\stylesheet{\s1\snext1\fs30\big style;}}`+
		`\pard\plain\s1 big\par\pard\plain\s0 small\par}`))
	// Only the first paragraph takes the style; the second has no style at all.
	if n := strings.Count(got, `<w:sz w:val="30"/>`); n != 2 {
		t.Errorf("%d looks of thirty half-points, want 2, the run and the end of its paragraph", n)
	}
	want(t, got, `<w:sz w:val="24"/>`)
}

// Word writes the description of a row twice, before and after its cells, and other
// programs only once for all the rows.
func TestRowDescriptions(t *testing.T) {
	word := `{\rtf1\ansi\trowd\trgaph108\trleft-108\cellx1000\cellx2000\pard\intbl{A\cell B\cell}\pard\intbl{\trowd\trgaph108\trleft-108\cellx1000\cellx2000\row}\pard after\par}`
	got := body(t, convert(t, word))
	want(t, got, `<w:tblInd w:w="-108" w:type="dxa"/>`)
	want(t, got, `<w:gridCol w:w="1108"/><w:gridCol w:w="1000"/></w:tblGrid>`)
	want(t, got, `<w:left w:w="108" w:type="dxa"/>`)
	if !strings.Contains(got[:strings.Index(got, "</w:tbl>")], ">B</w:t>") {
		t.Error("the text of the cells is not in the table")
	}
	got = body(t, convert(t, `{\rtf1\ansi\trowd\cellx1000\pard\intbl 1\cell\row\pard\intbl 2\cell\row\pard after\par}`))
	if n := strings.Count(got, "<w:tr>"); n != 2 {
		t.Errorf("%d rows, want 2", n)
	}
	// Two paragraphs in one cell, neither of them marked.
	got = body(t, convert(t, `{\rtf1\ansi\trowd\cellx1000 1\par 2\cell\row}`))
	if strings.Index(got, ">1</w:t>") < strings.Index(got, "<w:tc>") {
		t.Error("the first paragraph fell out of the cell")
	}
}

func TestNestedTable(t *testing.T) {
	got := body(t, convert(t, `{\rtf1\ansi\trowd\cellx5000\pard\intbl\itap2 in\nestcell{\*\nesttableprops\trowd\cellx900\nestrow}{\nonesttables\par}`+
		`\pard\intbl\itap1 out\cell\pard\intbl\trowd\cellx5000\row\pard\par}`))
	want(t, got, `<w:gridCol w:w="900"/>`)
	if n := strings.Count(got, "<w:tbl>"); n != 2 {
		t.Errorf("%d tables, want 2: %s", n, got)
	}
	in, out := strings.Index(got, ">in</w:t>"), strings.Index(got, ">out</w:t>")
	if in < 0 || out < in || strings.Index(got, "</w:tbl>") > out {
		t.Error("the inner table is not before the text of its cell")
	}
}

func TestPaper(t *testing.T) {
	// The paper as Word writes it, already turned; and a section goes back to it.
	got := body(t, convert(t, `{\rtf1\ansi\paperw16838\paperh11906\margl700\landscape\sectd\sbknone\pard A\par\sect\sectd B\par}`))
	if n := strings.Count(got, `<w:pgSz w:w="16838" w:h="11906"/>`); n != 2 {
		t.Errorf("%d pages lie on their side, want 2: %s", n, got)
	}
	if strings.Count(got, `w:left="700"`) != 2 || strings.Count(got, `<w:type w:val="continuous"/>`) != 1 {
		t.Error("margin or kind of the sections: ", got)
	}
}

func TestShapes(t *testing.T) {
	got := body(t, convert(t, `{\rtf1\ansi A{\shp{\*\shpinst\shpleft100\shptop200\shpright1100\shpbottom700\shpbxmargin\shpbypage\shpwr2`+
		`{\sp{\sn shapeType}{\sv 202}}{\sp{\sn fillColor}{\sv 255}}{\shptxt boxed\par}}{\shprslt old}}\par}`))
	want(t, got, `relativeFrom="margin"><wp:posOffset>63500<`)
	want(t, got, `relativeFrom="page"><wp:posOffset>127000<`)
	want(t, got, `<wp:extent cx="635000" cy="317500"/>`)
	want(t, got, `<a:srgbClr val="FF0000"/>`)
	want(t, got, `>boxed</w:t>`)
	wantNot(t, got, "old")
	png := "89504e470d0a1a0a0000000d49484452"
	got = body(t, convert(t, `{\rtf1{\shp{\*\shpinst\shpright1000\shpbottom1000{\sp{\sn pib}{\sv {\pict\pngblip\picw9\pich9 `+png+`}}}}}\par}`))
	want(t, got, "<pic:pic>")
	want(t, got, `<wp:anchor `)
}

// A character style from the style sheet reaches the text that names it.
func TestCharacterStyle(t *testing.T) {
	got := body(t, convert(t, `{\rtf1\ansi{\stylesheet{\s1\fs24 Normal;}{\*\cs10\b\i Emphatic;}}`+
		`\pard\plain{\cs10\fs24 loud }quiet\par}`))
	want(t, got, "<w:b/>")
	want(t, got, "<w:i/>")
	want(t, got, ">loud </w:t>")
	if s := letters(t, convert(t, `{\rtf1\ansi{\stylesheet{\*\cs10\b\i Emphatic;}}\pard\plain{\cs10\fs24 x}\par}`)); s != "x" {
		t.Errorf("got %q", s)
	}
}

// The high half of a pair from \u that nothing completes is still written out.
func TestBrokenPair(t *testing.T) {
	got := letters(t, convert(t, `{\rtf1\ansi\u-10179?X\par}`))
	if got != "\uFFFDX" {
		t.Errorf("got %q, want the broken half and the letter", got)
	}
	// A whole pair is still one letter.
	if got := letters(t, convert(t, `{\rtf1\ansi\u-10179?\u-8704?\par}`)); got != "\U0001F600" {
		t.Errorf("got %q", got)
	}
}

// What comes after the last \cell of a row is not lost when the row ends, the
// same as when the file ends without \row.
func TestRowKeepsOpenCell(t *testing.T) {
	with := letters(t, convert(t, `{\rtf1\ansi\trowd\cellx1000\cellx2000 A\cell B\cell stray\row}`))
	without := letters(t, convert(t, `{\rtf1\ansi\trowd\cellx1000\cellx2000 A\cell B\cell stray}`))
	if with != without {
		t.Errorf("\\row gave %q, the file without it %q", with, without)
	}
	if with != "ABstray" {
		t.Errorf("got %q, want the text after the last cell", with)
	}
	// A nested table still open at the outer \row stays on the page.
	docx := convert(t, `{\rtf1\ansi\trowd\cellx5000\pard\intbl\itap2 in\nestcell{\*\nesttableprops\trowd\cellx900\nestrow}`+
		`\pard\intbl\itap1\trowd\cellx5000\row out\par}`)
	if n := strings.Count(body(t, docx), "<w:tbl>"); n != 2 {
		t.Errorf("%d tables, want 2", n)
	}
	if s := letters(t, docx); s != "inout" {
		t.Errorf("got %q, want the text of both tables", s)
	}
}

func TestCheckBoxBorderDropCap(t *testing.T) {
	got := body(t, convert(t, `{\rtf1 {\field{\*\fldinst {FORMCHECKBOX {\*\formfield{\fftype1\ffres25\ffdefres1\ffhps24}}}}{\fldrslt }}`+
		`{\chbrdr\brdrs\brdrw10 x}\par\pard\dropcapli3\dropcapt1 N\par}`))
	for _, want := range []string{`<w:ffData><w:checkBox><w:sizeAuto/><w:checked w:val="1"/>`, `<w:bdr w:val="single" w:sz="4"/>`,
		`<w:framePr w:dropCap="drop" w:lines="3" `} {
		if !strings.Contains(got, want) {
			t.Error(want, got)
		}
	}
}
