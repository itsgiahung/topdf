package drawml

import "testing"

// Arcs make the rounded corners and circles of a custom outline.
func TestCustomGeomKeepsArcs(t *testing.T) {
	g := node(t, `<a:custGeom xmlns:a="a"><a:pathLst><a:path w="10" h="10"><a:moveTo><a:pt x="10" y="5"/></a:moveTo><a:arcTo wR="5" hR="5" stAng="0" swAng="21600000"/><a:close/></a:path></a:pathLst></a:custGeom>`)
	want(t, customGeom(g), `<a:arcTo wR="5" hR="5" stAng="0" swAng="21600000"/>`)
}
