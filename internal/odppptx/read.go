package odppptx

import (
	"encoding/xml"
	"io"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// nd is an element of the file. The text of a paragraph is mixed with its
// elements, in order, so a text node is kept as a child with no name.
type nd struct {
	name  string            // local name, "" for text
	space string            // its prefix
	attr  map[string]string // by "prefix:local"
	kids  []*nd
	text  string
}

// parse reads a part into a tree, with the same bounds as ooxml.File.XML.
func parse(data []byte, nodes *int) (*nd, error) {
	d := ooxml.NewTokens(data)
	top := &nd{}
	open := []*nd{top}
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
			if *nodes -= cost; *nodes < 0 || len(open) > maxDepth {
				return nil, ooxml.ErrTooBig
			}
			n := &nd{name: t.Name.Local, space: t.Name.Space, attr: map[string]string{}}
			for _, a := range t.Attr {
				if a.Name.Space == "xmlns" || a.Name.Local == "xmlns" {
					continue
				}
				key := a.Name.Local
				if a.Name.Space != "" {
					key = a.Name.Space + ":" + key
				}
				if len(a.Value) <= 4096 {
					n.attr[key] = a.Value
				}
			}
			at := open[len(open)-1]
			at.kids = append(at.kids, n)
			open = append(open, n)
		case xml.EndElement:
			if len(open) == 1 {
				return nil, ooxml.ErrBroken
			}
			open = open[:len(open)-1]
		case xml.CharData:
			if *nodes -= cost; *nodes < 0 {
				return nil, ooxml.ErrTooBig
			}
			at := open[len(open)-1]
			at.kids = append(at.kids, &nd{text: string(t)})
		}
	}
	if len(open) != 1 {
		return nil, ooxml.ErrBroken
	}
	for _, k := range top.kids {
		if k.name != "" {
			return k, nil
		}
	}
	return nil, ooxml.ErrBroken
}

// a gives the attribute of a name such as "fo:font-size", or "".
func (n *nd) a(key string) string {
	if n == nil {
		return ""
	}
	return n.attr[key]
}

// is says whether an element has a name, which may be written with the prefix
// that the file gives its namespace, as in "draw:frame" or "frame".
func (n *nd) is(name string) bool {
	if n == nil || n.name == "" {
		return false
	}
	if i := strings.IndexByte(name, ':'); i >= 0 {
		return n.name == name[i+1:] && (n.space == name[:i] || n.space == "")
	}
	return n.name == name
}

// find follows a path of element names from here, and gives the first match.
func (n *nd) find(names ...string) *nd {
	for _, name := range names {
		if n == nil {
			return nil
		}
		var next *nd
		for _, k := range n.kids {
			if k.is(name) {
				next = k
				break
			}
		}
		n = next
	}
	return n
}

// all gives the children of one name.
func (n *nd) all(name string) []*nd {
	if n == nil {
		return nil
	}
	var out []*nd
	for _, k := range n.kids {
		if k.is(name) {
			out = append(out, k)
		}
	}
	return out
}

// The marks that raw puts where the file says how the white space is meant: a
// space that must stay, a tab, a line break and the end of a paragraph.
const (
	markSpace = '\u0001'
	markTab   = '\u0002'
	markBreak = '\u0003'
	markPara  = '\u0004'
)

// raw gives the text of an element and of everything under it, in order, with
// those marks stood in for what they mean. ODF writes a second space as an
// element of its own, so the rest of the white space of the file collapses.
func (n *nd) raw() string {
	var b strings.Builder
	n.write(&b)
	return b.String()
}

func (n *nd) write(b *strings.Builder) {
	if n.name == "" {
		b.WriteString(n.text)
		return
	}
	switch n.name {
	case "s":
		b.WriteString(strings.Repeat(string(markSpace), int(min(max(n.Int("text:c", 1), 1), 200))))
		return
	case "tab":
		b.WriteRune(markTab)
		return
	case "line-break":
		b.WriteRune(markBreak)
		return
	case "p", "h", "list-item", "list-header":
		if b.Len() > 0 {
			b.WriteRune(markPara)
		}
	case "note", "annotation", "comment", "frame", "image", "g", "custom-shape",
		"page-thumbnail", "object", "object-ole", "soft-page-break":
		return // an object inside text puts no words in the paragraph
	}
	for _, k := range n.kids {
		k.write(b)
	}
}

// plain gives the words of raw as one line, with every run of white space made
// a single space.
func plain(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case r == markTab:
			b.WriteByte('\t')
			space = false
		case r == markBreak, r == markPara:
			b.WriteByte('\n')
			space = false
		case r == markSpace, r == ' ', r == '\t', r == '\n', r == '\r':
			if !space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = true
		default:
			b.WriteRune(r)
			space = false
		}
	}
	return strings.TrimRight(b.String(), " ")
}

// Int gives an attribute as a number within ±2³¹; missing or wrong gives def.
func (n *nd) Int(name string, def int64) int64 {
	v, ok := number(n.a(name))
	if !ok {
		return def
	}
	return v
}

// Bool gives an attribute that is on or off.
func (n *nd) Bool(name string, def bool) bool {
	switch n.a(name) {
	case "true", "1", "on":
		return true
	case "false", "0", "off":
		return false
	}
	return def
}
