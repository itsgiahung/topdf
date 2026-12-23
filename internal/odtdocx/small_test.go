package odtdocx

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestPresetNames(t *testing.T) {
	for kind, want := range map[string]string{
		"ooxml-star5": "star5", "ooxml-a b": "rect", "ooxml-": "rect", "mso-spt3": "ellipse", "mso-spt9999": "rect",
		"ellipse": "ellipse", "round-rectangle": "roundRect", "triangle": "triangle", "right-triangle": "rtTriangle",
		"diamond": "diamond", "pentagon": "homePlate", "hexagon": "hexagon", "octagon": "octagon", "star4": "star4",
		"star5": "star5", "star6": "star6", "star8": "star8", "right-arrow": "rightArrow", "left-arrow": "leftArrow",
		"up-arrow": "upArrow", "down-arrow": "downArrow", "left-right-arrow": "leftRightArrow",
		"up-down-arrow": "upDownArrow", "chevron": "chevron", "cylinder": "can", "can": "can", "cube": "cube",
		"cloud": "cloud", "cross": "plus", "heart": "heart", "moon": "moon", "sun": "sun", "plaque": "plaque",
		"frame": "frame", "quad-arrow": "quadArrow", "circular-arrow": "circularArrow", "left-brace": "leftBrace",
		"right-brace": "rightBrace", "flowchart-decision": "flowChartDecision", "flowchart-process": "flowChartProcess",
		"flowchart-data": "flowChartInputOutput", "flowchart-predefined-process": "flowChartPredefinedProcess",
		"flowchart-document": "flowChartDocument", "flowchart-terminator": "flowChartTerminator",
		"bent-arrow": "bentArrow", "notched-right-arrow": "notchedRightArrow",
		"striped-right-arrow": "stripedRightArrow", "line": "line", "unheard-of": "rect",
	} {
		if got := presetOf(kind); got != want {
			t.Errorf("%s = %s, want %s", kind, got, want)
		}
	}
}

func TestCropAndBullets(t *testing.T) {
	var picture bytes.Buffer
	png.Encode(&picture, image.NewGray(image.Rect(0, 0, 100, 200)))
	// 200 by 100 dots are 150 by 75 points: a quarter off each side.
	got := cropOf("rect(37.5pt, 18.75pt, 37.5pt, 18.75pt)", picture.Bytes())
	if want := `<a:srcRect l="25000" t="25000" r="25000" b="25000"/>`; got != want {
		t.Error(got)
	}
	if cropOf("rect(150pt, 0pt, 150pt, 0pt)", picture.Bytes()) != "" || cropOf("rect(1pt)", nil) != "" {
		t.Error("an impossible crop was taken")
	}
	for _, c := range []struct{ v, font, want string }{
		{"", "", "•"}, {"-", "", "-"}, {"\uF0A7", "Arial", "▪"}, {"\uF0FC", "Arial", "✓"},
		{"\uF0E0", "Arial", "→"}, {"\uF0B7", "Symbol", "•"}, {"\uF041", "Wingdings", "\uF041"}, {"\uF041", "Arial", "•"},
	} {
		if got := bulletChar(c.v, c.font); got != c.want {
			t.Errorf("bullet %q in %s = %q, want %q", c.v, c.font, got, c.want)
		}
	}
	d := &doc{}
	if d.styleNode("paragraph", "none") != nil {
		t.Error("a style from nowhere")
	}
}

// "left" and "right" follow the direction of the text.
func TestAlignInRightToLeft(t *testing.T) {
	auto := `<style:style style:name="L" style:family="paragraph"><style:paragraph-properties fo:text-align="left" style:writing-mode="rl-tb"/></style:style>` +
		`<style:style style:name="R" style:family="paragraph"><style:paragraph-properties fo:text-align="right" style:writing-mode="rl-tb"/></style:style>`
	b := shapeDoc(t, one(t, auto, `<text:p text:style-name="L">mot</text:p><text:p text:style-name="R">hai</text:p>`))
	for _, s := range []string{`>mot<`, `>hai<`, `<w:bidi/>`} {
		want(t, b, s)
	}
}
