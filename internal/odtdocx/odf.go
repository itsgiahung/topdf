package odtdocx

import (
	"encoding/xml"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// The reader keeps its own tree for content.xml and styles.xml because ODF
// needs more than ooxml.Node gives: the order of text against the elements,
// and attributes with their prefix, since one local name lives in several
// namespaces ("style:width" and "svg:width", "style:name" and "draw:name").
type node struct {
	name string // local name, or "#text"
	text string // only for "#text"
	attr map[string]string
	kids []*node
}

// a gives an attribute by its key, "text:style-name".
func (n *node) a(key string) string {
	if n == nil {
		return ""
	}
	return n.attr[key]
}

// kid gives the first child element of a name.
func (n *node) kid(name string) *node {
	if n == nil {
		return nil
	}
	for _, k := range n.kids {
		if k.name == name {
			return k
		}
	}
	return nil
}

// kids gives the children of a name.
func (n *node) kidsOf(name string) []*node {
	if n == nil {
		return nil
	}
	var out []*node
	for _, k := range n.kids {
		if k.name == name {
			out = append(out, k)
		}
	}
	return out
}

// parsePart reads a whole XML part within the same bounds as ooxml.XML.
func parsePart(data []byte) (*node, error) {
	if len(data) == 0 {
		return nil, nil
	}
	d := ooxml.NewTokens(data)
	top := &node{name: "#root"}
	open := []*node{top}
	var n int
	for {
		t, cost, err := d.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := t.(type) {
		case xml.StartElement:
			if n += cost; n > maxNodes || len(open) > maxDepth {
				return nil, ooxml.ErrTooBig
			}
			e := &node{name: t.Name.Local, attr: make(map[string]string, len(t.Attr))}
			for _, a := range t.Attr {
				e.attr[a.Name.Space+":"+a.Name.Local] = a.Value
			}
			par := open[len(open)-1]
			par.kids = append(par.kids, e)
			open = append(open, e)
		case xml.EndElement:
			if len(open) == 1 {
				return nil, ooxml.ErrBroken
			}
			open = open[:len(open)-1]
		case xml.CharData:
			// Comments cut a text into pieces; joining them takes time.
			if n += cost; n > maxNodes {
				return nil, ooxml.ErrTooBig
			}
			par := open[len(open)-1]
			if k := len(par.kids) - 1; k >= 0 && par.kids[k].name == "#text" && len(par.kids[k].text) < 4096 {
				par.kids[k].text += string(t)
				continue
			}
			par.kids = append(par.kids, &node{name: "#text", text: string(t)})
		}
	}
	if len(open) != 1 {
		return nil, ooxml.ErrBroken
	}
	for _, k := range top.kids {
		if k.name != "#text" {
			return k, nil
		}
	}
	return nil, ooxml.ErrBroken
}

// num reads a number of the file within ±2³⁰; missing or wrong gives def.
func num(v string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return int(max(-1<<30, min(1<<30, n)))
}

// length gives a length in points. ok is false for a value that is missing,
// "auto", "none", or a percentage, which the caller reads with percent.
func length(v string) (float64, bool) {
	v = strings.TrimSpace(v)
	i := 0
	for i < len(v) && (v[i] == '-' || v[i] == '+' || v[i] == '.' || (v[i] >= '0' && v[i] <= '9')) {
		i++
	}
	f, err := strconv.ParseFloat(v[:i], 64)
	if err != nil || math.Abs(f) > 1e6 {
		return 0, false
	}
	switch strings.TrimSpace(v[i:]) {
	case "pt":
		return f, true
	case "cm":
		return f * 72 / 2.54, true
	case "mm":
		return f * 72 / 25.4, true
	case "in":
		return f * 72, true
	case "pc":
		return f * 12, true
	case "px":
		return f * 72 / 96, true
	}
	return 0, false
}

// percent reads a value such as "120%" and gives 1.2.
func percent(v string) (float64, bool) {
	v = strings.TrimSpace(v)
	if !strings.HasSuffix(v, "%") {
		return 0, false
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, "%")), 64)
	if err != nil || math.Abs(f) > 1e6 {
		return 0, false
	}
	return f / 100, true
}

// color gives "RRGGBB" of "#rrggbb", or "" for none and transparent.
func color(v string) string {
	if len(v) != 7 || v[0] != '#' {
		return ""
	}
	if _, err := strconv.ParseUint(v[1:], 16, 32); err != nil {
		return ""
	}
	return strings.ToUpper(v[1:])
}

// twips turns points into twentieths of a point, the unit of w:ind and w:spacing.
func twips(pt float64) int { return int(math.Round(pt * 20)) }

// emu turns points into the unit of drawings.
func emu(pt float64) int { return int(math.Round(pt * 12700)) }
