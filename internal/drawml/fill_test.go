package drawml

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

const nsA = ` xmlns:a="a" xmlns:p="p" xmlns:r="r"`

// The fills that the renderer lacks become ones that it has.
func TestFills(t *testing.T) {
	stops := func(alpha string) string {
		return `<a:gsLst><a:gs pos="100000"><a:srgbClr val="0000FF"/></a:gs><a:gs pos="0"><a:srgbClr val="FF0000">` + alpha + `</a:srgbClr></a:gs></a:gsLst>`
	}
	for name, c := range map[string]struct{ fill, want string }{
		"none":              {`<a:noFill/>`, ""},
		"linear":            {`<a:gradFill>` + stops("") + `<a:lin ang="5400000"/></a:gradFill>`, `<a:lin ang="5400000" scaled="0"/>`},
		"rectangle path":    {`<a:gradFill>` + stops("") + `<a:path path="rect"><a:fillToRect l="50000" t="50000" r="50000" b="50000"/></a:path></a:gradFill>`, `<a:path path="rect"><a:fillToRect l="50000"`},
		"circle":            {`<a:gradFill>` + stops("") + `<a:path path="circle"><a:fillToRect l="50000" t="50000" r="50000" b="50000"/></a:path></a:gradFill>`, `<a:blipFill>`},
		"glass":             {`<a:gradFill>` + stops(`<a:alpha val="40000"/>`) + `<a:lin ang="2700000"/></a:gradFill>`, `<a:blipFill>`},
		"glass rectangle":   {`<a:gradFill>` + stops(`<a:alpha val="40000"/>`) + `<a:path path="rect"><a:fillToRect l="10000" t="10000" r="10000" b="10000"/></a:path></a:gradFill>`, `<a:blipFill>`},
		"one colour":        {`<a:gradFill><a:gsLst><a:gs pos="0"><a:srgbClr val="123456"/></a:gs></a:gsLst></a:gradFill>`, `<a:solidFill><a:srgbClr val="123456">`},
		"empty gradient":    {`<a:gradFill/>`, ""},
		"pattern two":       {`<a:pattFill><a:fgClr><a:srgbClr val="000000"/></a:fgClr><a:bgClr><a:srgbClr val="FFFFFF"/></a:bgClr></a:pattFill>`, `<a:solidFill>`},
		"pattern front":     {`<a:pattFill><a:fgClr><a:srgbClr val="010203"/></a:fgClr></a:pattFill>`, `010203`},
		"pattern back":      {`<a:pattFill><a:bgClr><a:srgbClr val="040506"/></a:bgClr></a:pattFill>`, `040506`},
		"pattern of nought": {`<a:pattFill/>`, ""},
	} {
		c2 := newContext(t, nil)
		got := drawXML(t, c2, `<p:sp`+nsA+`><p:spPr><a:prstGeom prst="rect"/>`+c.fill+`</p:spPr></p:sp>`, Box{W: 914400, H: 457200})
		t.Run(name, func(t *testing.T) {
			// A shape with no fill and no line leaves nothing to draw.
			if c.want == "" && got != "" {
				t.Errorf("drawn: %s", got)
			}
			want(t, got, c.want)
		})
	}
}

// Pictures are recoloured and mirrored as the file asks.
func TestPictureAdjustments(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for x := range 4 {
		img.Set(x, x, color.NRGBA{200, 100, 50, 255})
	}
	var file bytes.Buffer
	if err := png.Encode(&file, img); err != nil {
		t.Fatal(err)
	}
	for name, blip := range map[string]string{
		"bright":  `<a:lum bright="20000" contrast="30000"/>`,
		"dull":    `<a:lum bright="-20000" contrast="-30000"/>`,
		"grey":    `<a:grayscl/><a:alphaModFix amt="50000"/>`,
		"two ink": `<a:duotone><a:srgbClr val="000000"/><a:srgbClr val="FF8800"/></a:duotone>`,
	} {
		c := newContext(t, map[string]string{"ppt/media/a.png": file.String()})
		got := drawXML(t, c, `<p:pic`+nsA+`><p:blipFill><a:blip r:embed="rId9">`+blip+`</a:blip></p:blipFill>`+
			`<p:spPr><a:xfrm flipH="1" flipV="1"/><a:prstGeom prst="rect"/></p:spPr></p:pic>`, Box{W: 914400, H: 914400})
		t.Run(name, func(t *testing.T) { want(t, got, `<a:blip r:embed=`) })
	}
}
