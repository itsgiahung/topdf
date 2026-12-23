package odsxlsx

import (
	"encoding/xml"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

const (
	maxNodes      = 3_000_000 // elements and text nodes of all parts together
	maxDepth      = 200
	maxCells      = 1_000_000 // cells with a value or a look, over the whole book
	maxChain      = 32        // style:parent-style-name steps before giving up
	maxRunsInCell = 2000
)

// el is an element of an ODF part. Names lose their prefix; the text between
// elements is kept as "#text" elements, so the order of text and elements is
// the one of the file.
type el struct {
	name  string
	text  string
	attrs []xml.Attr
	kids  []*el
}

// parse reads a part into a tree. The count of nodes is shared by every part
// of the file, like File.XML counts them.
func parse(f *ooxml.File, part string, nodes *int) (*el, error) {
	data, err := f.Part(part)
	if err != nil || data == nil {
		return nil, err
	}
	d := ooxml.NewTokens(data)
	top := &el{name: "#root"}
	open := []*el{top}
	for {
		t, cost, err := d.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		at := open[len(open)-1]
		switch t := t.(type) {
		case xml.StartElement:
			if *nodes -= cost; *nodes < 0 || len(open) > maxDepth {
				return nil, ooxml.ErrTooBig
			}
			n := &el{name: t.Name.Local, attrs: t.Attr}
			at.kids = append(at.kids, n)
			open = append(open, n)
		case xml.EndElement:
			if len(open) == 1 {
				return nil, ooxml.ErrBroken
			}
			open = open[:len(open)-1]
		case xml.CharData:
			if len(open) == 1 { // white space around the root element
				continue
			}
			if *nodes -= cost; *nodes < 0 {
				return nil, ooxml.ErrTooBig
			}
			at.kids = append(at.kids, &el{name: "#text", text: string(t)})
		}
	}
	if len(top.kids) == 0 || len(open) != 1 {
		return nil, ooxml.ErrBroken
	}
	return top.kids[0], nil
}

// kid follows a path of names and gives the first match, or nil.
func (e *el) kid(names ...string) *el {
	for _, name := range names {
		if e == nil {
			return nil
		}
		var next *el
		for _, k := range e.kids {
			if k.name == name {
				next = k
				break
			}
		}
		e = next
	}
	return e
}

// all gives the direct children of a name.
func (e *el) all(name string) (out []*el) {
	if e == nil {
		return nil
	}
	for _, k := range e.kids {
		if k.name == name {
			out = append(out, k)
		}
	}
	return out
}

// attr gives an attribute by the name without its prefix, or "".
func (e *el) attr(name string) string {
	if e == nil {
		return ""
	}
	for _, a := range e.attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// has tells whether an attribute is there, even when it is empty.
func (e *el) has(name string) bool {
	if e == nil {
		return false
	}
	for _, a := range e.attrs {
		if a.Name.Local == name {
			return true
		}
	}
	return false
}

// content gives the text of an element, not of its children of other names.
func (e *el) content() string {
	if e == nil {
		return ""
	}
	if len(e.kids) == 0 {
		return e.text
	}
	var b strings.Builder
	for _, k := range e.kids {
		if k.name == "#text" {
			b.WriteString(k.text)
		}
	}
	return b.String()
}

// allText gives the text of an element and of every element inside it.
func (e *el) allText() string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	for _, k := range e.kids {
		if k.name == "#text" {
			b.WriteString(k.text)
		} else {
			b.WriteString(k.allText())
		}
	}
	if len(e.kids) == 0 {
		b.WriteString(e.text)
	}
	return b.String()
}

// numAttr reads a decimal attribute.
func (e *el) numAttr(name string) (float64, bool) {
	v := strings.TrimSpace(e.attr(name))
	if v == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(v, 64)
	return f, err == nil && !math.IsNaN(f)
}

// intAttr reads a whole number attribute within the bounds of a cell count.
func (e *el) intAttr(name string, def int) int {
	f, ok := e.numAttr(name)
	if !ok || f < 0 || f > maxCells {
		return def
	}
	return int(f)
}

// spanAttr reads a count of rows or columns, kept within what a sheet has.
func (e *el) spanAttr(name string, hi int) int {
	f, ok := e.numAttr(name)
	if !ok || f < 1 {
		return 1
	}
	return int(min(f, float64(hi)))
}

// flagAttr reads an attribute that is on or off.
func (e *el) flagAttr(name string, def bool) bool {
	switch e.attr(name) {
	case "true", "1":
		return true
	case "false", "0":
		return false
	}
	return def
}

// inch turns an ODF length into inches. Percentages and wrong values give
// false.
func inch(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	switch {
	case strings.HasSuffix(s, "in"):
		return num(s[:len(s)-2])
	case strings.HasSuffix(s, "cm"):
		v, ok := num(s[:len(s)-2])
		return v / 2.54, ok
	case strings.HasSuffix(s, "mm"):
		v, ok := num(s[:len(s)-2])
		return v / 25.4, ok
	case strings.HasSuffix(s, "pt"):
		v, ok := num(s[:len(s)-2])
		return v / 72, ok
	case strings.HasSuffix(s, "pc"):
		v, ok := num(s[:len(s)-2])
		return v / 6, ok
	case strings.HasSuffix(s, "px"):
		v, ok := num(s[:len(s)-2])
		return v / 96, ok
	}
	return 0, false
}

func num(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || v != v { // NaN
		return 0, false
	}
	return v, true
}

// points turns an ODF length into points.
func points(s string) (float64, bool) {
	v, ok := inch(s)
	return v * 72, ok
}

// colour turns an ODF colour into RRGGBB; "transparent" and wrong values give
// "".
func colour(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "transparent" || s[0] != '#' {
		return ""
	}
	h := s[1:]
	if len(h) == 8 { // RGBA in the order that LibreOffice writes
		h = h[:6]
	}
	if len(h) != 6 || strings.ContainsAny(h, " \t") {
		return ""
	}
	for _, c := range h {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return ""
		}
	}
	return strings.ToUpper(h)
}
