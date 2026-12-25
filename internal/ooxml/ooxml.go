// Package ooxml holds what the converters of .pptx and .xlsx share: reading the
// parts of an Office file, the colours of its theme, and writing a .docx.
package ooxml

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/unicode"
)

var (
	// ErrBroken means the file is damaged or not what its name says.
	ErrBroken = errors.New("ooxml: the file is damaged")
	// ErrTooBig means the file asks for more memory than a print job may take.
	ErrTooBig = errors.New("ooxml: the file is too big")
)

const (
	maxUnpacked = 256 << 20 // all parts together
	maxNodes    = 3_000_000 // elements of all parts together, about 150 bytes each
	maxDepth    = 200
)

// File is an opened .pptx, .xlsx or .docx.
type File struct {
	parts map[string]*zip.File
	room  int64
	nodes int
}

// Open reads the list of parts.
func Open(file []byte) (*File, error) {
	z, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		return nil, ErrBroken
	}
	f := &File{map[string]*zip.File{}, maxUnpacked, maxNodes}
	for _, p := range z.File {
		f.parts[strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(p.Name, `\`, "/"), "/"))] = p
	}
	return f, nil
}

// Has reports whether a part exists. Names of parts ignore case.
func (f *File) Has(name string) bool { return f.parts[strings.ToLower(name)] != nil }

// Part unpacks a part; nil and no error when there is none.
func (f *File) Part(name string) ([]byte, error) {
	p := f.parts[strings.ToLower(name)]
	if p == nil {
		return nil, nil
	}
	r, err := p.Open()
	if err != nil {
		return nil, ErrBroken
	}
	defer r.Close()
	// One piece of the size the zip states saves copies; it is not believed far.
	buf := bytes.NewBuffer(make([]byte, 0, int(min(p.UncompressedSize64, uint64(f.room), 16<<20))+bytes.MinRead))
	_, err = buf.ReadFrom(io.LimitReader(r, f.room+1))
	data := buf.Bytes()
	if f.room -= int64(len(data)); f.room < 0 {
		return nil, ErrTooBig
	}
	if err != nil {
		return nil, ErrBroken
	}
	return data, nil
}

// Rel is a relationship: what an r:id stands for.
type Rel struct {
	Type   string // the last word of the type: "slide", "image", "chart"
	Target string // full name of the part
}

// Rels gives the relationships of a part by id. Those that lead outside the
// file are left out, so nothing is ever fetched.
func (f *File) Rels(part string) (map[string]Rel, error) {
	dir, base := path.Split(part)
	root, err := f.XML(dir + "_rels/" + base + ".rels")
	out := map[string]Rel{}
	for _, r := range root.All("Relationship") {
		target := strings.ReplaceAll(r.Attr("Target"), `\`, "/")
		if r.Attr("TargetMode") == "External" || target == "" {
			continue
		}
		if target[0] != '/' {
			target = path.Join("/", dir, target)
		}
		out[r.Attr("Id")] = Rel{path.Base(r.Attr("Type")), strings.TrimPrefix(path.Clean(target), "/")}
	}
	return out, err
}

// Node is an XML element. Every method works on a nil Node and then gives
// nothing, so a path through missing elements needs no checks.
type Node struct {
	Name  string // without the prefix
	Attrs []xml.Attr
	Kids  []*Node
	Text  string // of this element alone, spaces kept
}

// XML parses a part; nil and no error when there is none. mc:AlternateContent is
// replaced by its Fallback, or by its Choice when that is all there is.
func (f *File) XML(name string) (*Node, error) {
	data, err := f.Part(name)
	if data == nil || err != nil {
		return nil, err
	}
	return f.parse(data)
}

// encoded finds the encoding that the first line of a part names.
var encoded = regexp.MustCompile(`^<\?xml[^>]*encoding=["']([\w-]+)`)

func (f *File) parse(data []byte) (*Node, error) {
	if bytes.HasPrefix(data, []byte("\xff\xfe")) || bytes.HasPrefix(data, []byte("\xfe\xff")) {
		data, _ = unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(data)
	} else if m := encoded.FindSubmatch(data); m != nil && !utf8.Valid(data) {
		if e, err := htmlindex.Get(string(m[1])); err == nil {
			data, _ = e.NewDecoder().Bytes(data)
		}
	}
	d := NewTokens(data)
	top := &Node{}
	open := []*Node{top}
	text := [][]byte{nil} // of the open elements; comments may cut it into many pieces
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
			if f.nodes -= cost; f.nodes < 0 || len(open) > maxDepth {
				return nil, ErrTooBig
			}
			n := &Node{Name: t.Name.Local, Attrs: t.Attr}
			at.Kids = append(at.Kids, n)
			open = append(open, n)
			text = append(text, nil)
		case xml.EndElement:
			if len(open) == 1 {
				return nil, ErrBroken
			}
			at.Kids = unwrap(at.Kids)
			at.Text = string(text[len(text)-1])
			open, text = open[:len(open)-1], text[:len(text)-1]
		case xml.CharData:
			text[len(text)-1] = append(text[len(text)-1], t...)
		}
	}
	if len(top.Kids) == 0 || len(open) != 1 {
		return nil, ErrBroken
	}
	return top.Kids[0], nil
}

func unwrap(kids []*Node) []*Node {
	var out []*Node
	for _, k := range kids {
		if k.Name != "AlternateContent" {
			out = append(out, k)
			continue
		}
		use := k.Kid("Fallback")
		if use == nil || len(use.Kids) == 0 {
			use = k.Kid("Choice")
		}
		if use != nil {
			out = append(out, use.Kids...)
		}
	}
	return out
}

// Kid follows a path of element names and gives the first match, or nil.
func (n *Node) Kid(names ...string) *Node {
next:
	for _, name := range names {
		if n == nil {
			return nil
		}
		for _, k := range n.Kids {
			if k.Name == name {
				n = k
				continue next
			}
		}
		return nil
	}
	return n
}

// All gives the direct children of a name.
func (n *Node) All(name string) (out []*Node) {
	if n == nil {
		return nil
	}
	for _, k := range n.Kids {
		if k.Name == name {
			out = append(out, k)
		}
	}
	return out
}

// Attr gives an attribute by its name without the prefix, or "". Where an
// element has both, such as id and r:id, use RID for the second.
func (n *Node) Attr(name string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attrs {
		if a.Name.Local == name && a.Name.Space != "r" {
			return a.Value
		}
	}
	return ""
}

// RID gives an attribute of the relationships namespace: "id", "embed", "link".
func (n *Node) RID(name string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attrs {
		if a.Name.Local == name && a.Name.Space != "" && a.Name.Space != "xmlns" {
			return a.Value
		}
	}
	return ""
}

// Int gives an attribute as a number within ±2³¹; missing or wrong gives def.
func (n *Node) Int(name string, def int64) int64 {
	v, err := strconv.ParseInt(strings.TrimSuffix(n.Attr(name), "%"), 10, 32)
	if err != nil {
		return def
	}
	return v
}

// Bool gives an attribute that is on or off.
func (n *Node) Bool(name string, def bool) bool {
	switch n.Attr(name) {
	case "1", "true", "on":
		return true
	case "0", "false", "off":
		return false
	}
	return def
}

// Val is the attribute val, which many elements have.
func (n *Node) Val() string { return n.Attr("val") }
