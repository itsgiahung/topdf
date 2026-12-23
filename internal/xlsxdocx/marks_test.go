package xlsxdocx

import (
	"strings"
	"testing"
)

func TestIconsAndAlignments(t *testing.T) {
	sheet := `<sheetData><row r="1"><c r="A1"><v>1</v></c><c r="B1"><v>9</v></c></row><row r="2">` + str("A2", "ab-") + `</row></sheetData>
<cols><col min="1" max="2" width="20"/></cols>
<conditionalFormatting sqref="A1:B1"><cfRule type="iconSet" priority="1"><iconSet iconSet="3Arrows" showValue="0">
<cfvo type="percent" val="0"/><cfvo type="percent" val="33"/><cfvo type="percent" val="67"/></iconSet></cfRule></conditionalFormatting>`
	more := parts{"xl/styles.xml": `<styleSheet><borders><border diagonalUp="1"><diagonal style="thin"/></border></borders>
<cellXfs><xf/><xf><alignment horizontal="fill"/></xf></cellXfs></styleSheet>`}
	body := one(t, strings.Replace(sheet, `r="A2"`, `r="A2" s="1"`, 1), more)
	check(t, "icons", body, `<a:srgbClr val="`+red+`"/>`, `<a:srgbClr val="`+green+`"/>`, `prst="rightArrow"`, `prst="line"`, `flipV="1"`, "ab-</w:t></w:r><w:r>")
	if strings.Contains(body, ">9</w:t>") {
		t.Error("the number of an icon without value shows")
	}
}

func TestClip(t *testing.T) {
	m := &measurer{room: 1000}
	f := font{name: "Arial", size: 10}
	all := m.layOut(plain("abcdefghij"), f, 0, false)[0]
	got, skipped := m.clip(all, f, all.width*.3, all.width*.7)
	if text := textOf(got.runs); len(text) < 3 || len(text) > 6 || strings.Contains(text, "a") || strings.Contains(text, "j") || skipped <= 0 {
		t.Errorf("%q from %v", text, skipped)
	}
}

func TestSpread(t *testing.T) {
	m := &measurer{room: 1000}
	f := font{name: "Arial", size: 10}
	l := m.layOut(plain("a b c"), f, 0, false)[0]
	m.spread(&l, f, 100)
	if got := textOf(l.runs); len(got) < 20 || strings.Join(strings.Fields(got), " ") != "a b c" || l.width > 100 {
		t.Errorf("%q %v", got, l.width)
	}
}

func TestHiddenColumnAsksNoHeight(t *testing.T) {
	sheet := `<cols><col min="2" max="2" hidden="1"/></cols><sheetData><row r="1">` + str("A1", "x") +
		strings.Replace(str("B1", strings.Repeat("long words ", 40)), `r="B1"`, `r="B1" s="2"`, 1) + `</row></sheetData>`
	body := one(t, sheet, nil)
	check(t, "hidden", body, `<w:trHeight w:val="300"`)
}

func TestHeaderScales(t *testing.T) {
	for doc, size := range map[string]string{"": `w:val="11.00"`, ` scaleWithDoc="0"`: `w:val="22.00"`} {
		sheet := `<sheetData><row r="1">` + str("A1", "x") + `</row></sheetData><pageSetup scale="50"/><headerFooter` + doc + `><oddHeader>head</oddHeader></headerFooter>`
		body := one(t, sheet, nil)
		at := strings.Index(body, ">head<")
		if at < 0 || !strings.Contains(body[:at][strings.LastIndex(body[:at], "<w:r>"):], size) {
			t.Errorf("%q: no %s", doc, size)
		}
	}
}

func TestDigitAndKnownWidths(t *testing.T) {
	m := &measurer{room: 1000}
	if got := m.digit(font{name: "Times New Roman", size: 13}); got != 6.5 {
		t.Errorf("digit %v", got)
	}
	// Tahoma is wider than the Arial that otherwise stands for it.
	tahoma, arial := m.width(plain("minimum"), font{name: "Tahoma", size: 10}), m.width(plain("minimum"), font{name: "Arial", size: 10})
	if tahoma == arial || looseness(font{name: "Tahoma"}) != 1 {
		t.Errorf("Tahoma %v, Arial %v", tahoma, arial)
	}
}
