package drawml

import "testing"

func TestTableCellDirections(t *testing.T) {
	tbl := `<p:graphicFrame><p:xfrm><a:off x="0" y="0"/><a:ext cx="2000000" cy="400000"/></p:xfrm><a:graphic><a:graphicData uri="http://x/table"><a:tbl><a:tblPr firstRow="1"/><a:tblGrid><a:gridCol w="1000000"/><a:gridCol w="1000000"/></a:tblGrid>` +
		`<a:tr h="400000"><a:tc><a:txBody><a:bodyPr/><a:p><a:r><a:t>dung</a:t></a:r><a:br/><a:r><a:t>hai dong</a:t></a:r></a:p></a:txBody><a:tcPr vert="vert270"><a:lnL w="12700"><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill></a:lnL><a:lnT w="12700"><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill></a:lnT><a:lnR w="12700"><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill></a:lnR><a:lnB w="12700"><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill></a:lnB></a:tcPr></a:tc>` +
		`<a:tc><a:txBody><a:bodyPr/><a:p/></a:txBody></a:tc></a:tr></a:tbl></a:graphicData></a:graphic></p:graphicFrame>`
	got := drawXML(t, newContext(t, nil), tbl, Box{W: 2000000, H: 400000})
	for _, s := range []string{"dung", "vert270", "FF0000"} {
		want(t, got, s)
	}
}

// An embedded object is shown by the picture kept with it, and a symbol keeps
// its own font.
func TestObjectPictureAndSymbol(t *testing.T) {
	c := newContext(t, nil)
	got := drawXML(t, c, `<p:graphicFrame><p:xfrm><a:off x="0" y="0"/><a:ext cx="1000" cy="500"/></p:xfrm><a:graphic><a:graphicData uri="http://x/ole"><p:oleObj><p:pic><p:blipFill><a:blip r:embed="rId9"/></p:blipFill><p:spPr/></p:pic></p:oleObj></a:graphicData></a:graphic></p:graphicFrame>`, Box{})
	want(t, got, "<a:blip ")
	got = drawXML(t, c, `<p:sp><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="900000" cy="500000"/></a:xfrm><a:prstGeom prst="rect"/></p:spPr><p:txBody><a:bodyPr/><a:p><a:r><a:rPr><a:latin typeface="Arial"/><a:sym typeface="Wingdings"/></a:rPr><a:t>`+"\uF0E0"+`</a:t></a:r></a:p></p:txBody></p:sp>`, Box{})
	want(t, got, `w:ascii="Wingdings"`)
}
