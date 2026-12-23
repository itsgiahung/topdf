package pptxdocx

import (
	"strings"
	"testing"
)

// SmartArt is drawn from the drawing the file keeps beside its data.
func TestSmartArtDrawing(t *testing.T) {
	const a = ` xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"`
	const r = ` xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	frame := `<p:graphicFrame><p:xfrm><a:off x="100000" y="100000"/><a:ext cx="5000000" cy="3000000"/></p:xfrm><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/diagram"><dgm:relIds xmlns:dgm="d" r:dm="rId7"/></a:graphicData></a:graphic></p:graphicFrame>`
	data := `<dgm:dataModel xmlns:dgm="d"><dgm:extLst><a:ext` + a + `><dsp:dataModelExt xmlns:dsp="s" relId="rId8"/></a:ext></dgm:extLst></dgm:dataModel>`
	drawing := `<dsp:drawing xmlns:dsp="s"` + a + `><dsp:spTree><dsp:sp><dsp:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="2000000" cy="1000000"/></a:xfrm><a:prstGeom prst="rect"/><a:solidFill><a:srgbClr val="00FF00"/></a:solidFill></dsp:spPr><dsp:txBody><a:bodyPr/><a:p><a:r><a:t>Buoc mot</a:t></a:r></a:p></dsp:txBody></dsp:sp></dsp:spTree></dsp:drawing>`
	slide := `<?xml version="1.0"?><p:sld ` + ns + r + `><p:cSld><p:spTree>` + frame + `</p:spTree></p:cSld></p:sld>`
	docx, err := ToDocx(pack(t, map[string]string{
		"_rels/.rels":                       `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="ppt/presentation.xml"/></Relationships>`,
		"ppt/presentation.xml":              presentationXML,
		"ppt/_rels/presentation.xml.rels":   presentationRels,
		"ppt/slideMasters/slideMaster1.xml": masterXML,
		"ppt/slideLayouts/slideLayout1.xml": layoutXML,
		"ppt/theme/theme1.xml":              themeXML,
		"ppt/slides/slide1.xml":             slide,
		"ppt/slides/_rels/slide1.xml.rels":  `<Relationships><Relationship Id="rId7" Type="x/diagramData" Target="../diagrams/data1.xml"/><Relationship Id="rId8" Type="http://schemas.microsoft.com/office/2007/relationships/diagramDrawing" Target="../diagrams/drawing1.xml"/></Relationships>`,
		"ppt/diagrams/data1.xml":            data,
		"ppt/diagrams/drawing1.xml":         drawing,
	}))
	if err != nil {
		t.Fatal(err)
	}
	got := body(t, docx)
	for _, s := range []string{"Buoc mot", "00FF00"} {
		if !strings.Contains(got, s) {
			t.Errorf("no %s", s)
		}
	}
}
