package msxls

import (
	"strings"
	"testing"
)

func words(v ...int) (d []byte) {
	for _, w := range v {
		d = le.AppendUint16(d, uint16(w))
	}
	return d
}

func TestFormulaText(t *testing.T) {
	b := &book{biff: 80}
	// MOD(ROW(),2)=0, and $A1>B$2 seen from B2: A is absolute, the row one up.
	for want, tokens := range map[string][]byte{
		"MOD(ROW(),2)=0": {0x22, 0, 8, 0, 0x1E, 2, 0, 0x21, 39, 0, 0x1E, 0, 0, 0x0B},
		`$A1>"a""b"`:     {0x2C, 0xFF, 0xFF, 0, 0x80, 0x17, 3, 0, 'a', '"', 'b', 0x0D},
		"SUM(B2:C3)":     {0x2D, 0, 0, 1, 0, 0, 0xC0, 1, 0xC0, 0x19, 0x10, 0, 0},
	} {
		if got, ok := b.formula(tokens, 1, 1); !ok || got != want {
			t.Errorf("%q %v, want %q", got, ok, want)
		}
	}
	for _, broken := range [][]byte{nil, {0x03}, {0x1E, 1}, {0x23, 1, 0, 0, 0}, {0x1E, 1, 0, 0x1E, 1, 0}, {0x22, 9, 4, 0}, {0x17, 9, 0, 'a'}} {
		if got, ok := b.formula(broken, 0, 0); ok {
			t.Errorf("% x gave %q", broken, got)
		}
	}
}

func TestConditionalFormats(t *testing.T) {
	b := &book{biff: 80, palette: map[int]uint32{10: 0xFF0000}}
	s := &sheet{book: b}
	s.readCondFmt(record{kind: recCondFmt, body: words(3, 2, 0, 9, 0, 0, 1, 0, 9, 0, 0)})
	five := []byte{0x1E, 5, 0}
	// A CF record: less than 5 on a solid fill of colour 10.
	cf := append([]byte{1, 6}, words(3, 0)...)
	cf = append(cf, words(0xFFFF, 0x203B, 0, 0x0400, 10<<7)...)
	cf = append(cf, five...)
	s.readCF(record{kind: recCF, body: cf})
	s.readCF(record{kind: recCF, body: append(append([]byte{2, 0}, words(1, 0, 0, 0, 0)...), 0x23)})
	s.readCF(record{kind: recCF, body: cf[:7]})
	s.readCFEx(append(make([]byte, 16), append(words(1, 0), 0, 0, 7, 0, 2)...))

	// A CF12 that says the same again, then a colour scale.
	s.readCondFmt(record{kind: recCondFmt12, body: append(make([]byte, 12), words(2, 4, 0, 9, 0, 0, 1, 0, 9, 0, 0)...)})
	tail := append(words(0), 0)              // no active formula, flags
	tail = append(tail, words(1, 0)...)      // priority, template
	tail = append(tail, make([]byte, 17)...) // its parameters
	again := append(make([]byte, 12), 1, 6)
	again = append(append(again, words(3, 0, 0, 0, 0)...), five...)
	s.readCF(record{kind: recCF12, body: append(again, tail...)})

	scale := append(make([]byte, 12), 3, 0)
	scale = append(append(scale, words(0, 0, 0, 0, 0)...), tail...)
	scale = append(scale, 0, 0, 0, 2, 2, 0)
	for _, kind := range []byte{2, 3} {
		scale = append(append(scale, kind, 0, 0), make([]byte, 8)...)
	}
	for range 2 {
		scale = append(append(scale, make([]byte, 8)...), 1, 0, 0, 0, 10, 0, 0, 0)
		scale = append(scale, make([]byte, 8)...)
	}
	s.readCF(record{kind: recCF12, body: scale})

	got := s.conds.xml()
	for _, want := range []string{
		`sqref="A1:A10"`, `type="cellIs" operator="lessThan" dxfId="0" priority="7" stopIfTrue="1"><formula>5</formula>`,
		`<cfvo type="min"/><cfvo type="max"/><color rgb="FFFF0000"/>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	if n := strings.Count(got, "<cfRule"); n != 2 {
		t.Errorf("%d rules: %s", n, got)
	}
	if want := `<dxf><fill><patternFill patternType="solid"><bgColor rgb="FFFF0000"/></patternFill></fill></dxf>`; b.dxfs[0] != want {
		t.Errorf("dxf %s", b.dxfs[0])
	}
}
