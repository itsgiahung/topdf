package drawml

import (
	"strings"
	"testing"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

func TestTextRect(t *testing.T) {
	c := &Context{}
	box := Box{W: 21600, H: 21600}
	of := func(geom string) ([4]int64, bool) { return c.textRect(readTree(`<spPr>`+geom+`</spPr>`), box) }
	if d, ok := of(`<prstGeom prst="cloudCallout"/>`); !ok || d != [4]int64{2977, 3262, 4513, 4263} {
		t.Errorf("cloud: %v %v", d, ok)
	}
	if d, ok := of(`<prstGeom prst="star5"/>`); !ok || d != [4]int64{} {
		t.Errorf("an unlisted outline gives the whole shape: %v %v", d, ok)
	}
	if _, ok := of(`<prstGeom prst="diagStripe"/>`); ok {
		t.Error("a text area off the middle is the renderer's")
	}
	if _, ok := of(`<custGeom><rect l="x1" t="t" r="r" b="b"/></custGeom>`); ok {
		t.Error("a custom text area is the renderer's")
	}
}

func TestSymbolAndOutline(t *testing.T) {
	for _, c := range []struct {
		sym, text string
		want      bool
	}{
		{"Wingdings", "\uf0e0 \uf04a", true}, {"Wingdings", "J", true}, {"Wingdings", "Hello", false},
		{"Wingdings", " ", false}, {"Arial", "J", false}, {"", "\uf0e0", false},
	} {
		if got := isSymbol(c.sym, c.text); got != c.want {
			t.Errorf("%q %q: %v", c.sym, c.text, got)
		}
	}
	c := &Context{Theme: &ooxml.Theme{}, Doc: &ooxml.Docx{}}
	rPr := readTree(`<rPr><ln><solidFill><srgbClr val="112233"/></solidFill></ln><solidFill><srgbClr val="FFFFFF"/></solidFill>` +
		`<highlight><srgbClr val="FFFF00"/></highlight></rPr>`)
	out := c.rPrXML(c.look(rPr, chain{}), "", 100000)
	for _, want := range []string{`<w:color w:val="FFFFFF"/>`, `w:fill="FFFF00"`, `<w14:srgbClr w14:val="112233"/>`} {
		if !strings.Contains(out, want) {
			t.Errorf("%s missing in %s", want, out)
		}
	}
}

func TestAdjustedPicture(t *testing.T) {
	a := (&Context{Theme: &ooxml.Theme{}}).adjustOf(readTree(`<blip><grayscl/><lum bright="50000"/></blip>`))
	if !a.gray || a.bright != 0.5 || a.share != 1 {
		t.Errorf("%+v", a)
	}
	if got := srcRect(readTree(`<srcRect l="1" t="2"/>`), true, true); got != `<a:srcRect r="1" b="2"/>` {
		t.Error(got)
	}
}

func TestGroupInTurnedGroup(t *testing.T) {
	f := frame{w: 100, h: 200, cw: 100, ch: 100}
	// A child on its side is stretched along the other axes, about its middle.
	if got := f.mapBox(Box{0, 0, 100, 100}, true); got != (Box{-50, 50, 200, 100}) {
		t.Error(got)
	}
}

// The style of a shape is its own, so it goes before what the placeholder says;
// a gradient without colours takes those of the style.
func TestStyleBeforePlaceholder(t *testing.T) {
	c := newContext(t, nil)
	c.Heirs = []*ooxml.Node{node(t, `<sp><spPr><noFill/><ln><noFill/></ln></spPr></sp>`)}
	shape := func(own string) string {
		return `<sp><spPr><xfrm><off x="0" y="0"/><ext cx="914400" cy="914400"/></xfrm>` + own + `</spPr>` +
			`<style><lnRef idx="1"><schemeClr val="accent2"/></lnRef><fillRef idx="2"><schemeClr val="accent1"/></fillRef></style></sp>`
	}
	want(t, drawXML(t, c, shape(""), Box{}), `<a:gradFill`, `ang="5400000"`, `val="ED7D31"`)
	want(t, drawXML(t, c, shape(`<gradFill><lin ang="2700000"/></gradFill>`), Box{}), `<a:gs pos="100000">`, `ang="2700000"`)
	if got := drawXML(t, c, shape(`<noFill/><ln><noFill/></ln>`), Box{}); got != "" {
		t.Errorf("a shape without fill and line: %s", got)
	}
}

// Points that are named with words stand at 1, 2, 3.
func TestScatterWords(t *testing.T) {
	ser := node(t, `<ser><idx val="0"/><xVal><strRef><strCache><pt idx="0"><v>1st</v></pt></strCache></strRef></xVal>`+
		`<yVal><numRef><numCache><pt idx="0"><v>8</v></pt><pt idx="2"><v>3</v></pt></numCache></numRef></yVal></ser>`)
	countAlong(ser)
	var got []string
	for _, pt := range ser.Kid("xVal", "numRef", "numCache").All("pt") {
		got = append(got, textOf(pt.Kid("v")))
	}
	if strings.Join(got, " ") != "1 3" {
		t.Errorf("%q", got)
	}
}
