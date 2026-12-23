package pptxdocx

import (
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// treeNode gives the root of a part, or nil when the part is missing.
func treeNode(p *part) *ooxml.Node {
	if p == nil {
		return nil
	}
	return p.node
}

// shapeTree gives the p:spTree of a slide, a layout or a master.
func shapeTree(p *part) *ooxml.Node {
	return treeNode(p).Kid("cSld", "spTree")
}

// placeholderOf gives the p:ph of a shape, or nil when it is not a placeholder.
func placeholderOf(n *ooxml.Node) *ooxml.Node {
	if n == nil {
		return nil
	}
	for _, k := range n.Kids {
		if !strings.HasPrefix(k.Name, "nv") {
			continue
		}
		if ph := k.Kid("nvPr", "ph"); ph != nil {
			return ph
		}
	}
	return nil
}

// placeholderType gives the type of a placeholder, "obj" when it says nothing.
func placeholderType(ph *ooxml.Node) string {
	if t := ph.Attr("type"); t != "" {
		return t
	}
	return "obj"
}

// matchPlaceholder gives the shape of a layout that stands for a placeholder of
// the slide: the one of the same index, else of the same type.
func matchPlaceholder(tree *ooxml.Node, ph *ooxml.Node) *ooxml.Node {
	if tree == nil || ph == nil {
		return nil
	}
	idx, typ := ph.Attr("idx"), placeholderType(ph)
	if idx != "" {
		for _, k := range tree.Kids {
			if p := placeholderOf(k); p != nil && p.Attr("idx") == idx {
				return k
			}
		}
	}
	for _, k := range tree.Kids {
		if p := placeholderOf(k); p != nil && placeholderType(p) == typ && (idx == "" || p.Attr("idx") == "") {
			return k
		}
	}
	return nil
}

// masterPlaceholder gives the shape of a master that a placeholder of this type
// takes after. A master numbers its placeholders on its own, so only the type
// counts, and it has no more than a title, a body and the three of the foot.
func masterPlaceholder(tree *ooxml.Node, typ string) *ooxml.Node {
	switch typ {
	case "title", "ctrTitle":
		typ = "title"
	case "dt", "ftr", "sldNum", "hdr", "sldImg":
	default:
		typ = "body"
	}
	if tree == nil {
		return nil
	}
	for _, k := range tree.Kids {
		if p := placeholderOf(k); p != nil && placeholderType(p) == typ {
			return k
		}
	}
	return nil
}

// heirList gives the shapes whose place, outline, fill and line a placeholder
// takes when it has none of its own.
func heirList(laySp, masSp *ooxml.Node) []*ooxml.Node {
	var out []*ooxml.Node
	for _, n := range []*ooxml.Node{laySp, masSp} {
		if n != nil {
			out = append(out, n)
		}
	}
	return out
}

// textOf gives the text of an element, or "" when there is none.
func textOf(n *ooxml.Node) string {
	if n == nil {
		return ""
	}
	return n.Text
}

// attrsOf gives the attributes of an element by their name.
func attrsOf(n *ooxml.Node) map[string]string {
	out := map[string]string{}
	if n == nil {
		return out
	}
	for _, a := range n.Attrs {
		if a.Name.Space == "" && a.Name.Local != "" && len(a.Value) < 40 {
			out[a.Name.Local] = a.Value
		}
	}
	return out
}

// isDiagram says whether a frame holds a SmartArt diagram.
func isDiagram(n *ooxml.Node) bool {
	return n.Name == "graphicFrame" && strings.HasSuffix(n.Kid("graphic", "graphicData").Attr("uri"), "/diagram")
}

// twips turns EMU into twentieths of a point, which w: attributes use.
func twips(emu int64) int64 {
	if emu < 0 {
		return -((-emu + 635/2) / 635)
	}
	return (emu + 635/2) / 635
}

func clampN(v, lo, hi int64) int64 { return max(lo, min(hi, v)) }

// intOf reads a number of the file within a bound that keeps it on the page.
func intOf(n *ooxml.Node, name string, def int64) int64 {
	return clampN(n.Int(name, def), -1<<30, 1<<30)
}
