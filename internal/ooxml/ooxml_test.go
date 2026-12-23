package ooxml

import (
	"archive/zip"
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

func pack(t *testing.T, parts map[string]string) *File {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, text := range parts {
		w, _ := z.Create(name)
		w.Write([]byte(text))
	}
	z.Close()
	f, err := Open(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestRead(t *testing.T) {
	f := pack(t, map[string]string{
		"ppt/a.xml": `<p:x xmlns:p="p" xmlns:r="r" id="5" r:id="rId1"><mc:AlternateContent><mc:Choice><p:new/></mc:Choice><mc:Fallback><p:old v="1"/></mc:Fallback></mc:AlternateContent><p:t> Đại học </p:t></p:x>`,
		"ppt/_rels/a.xml.rels": `<Relationships><Relationship Id="rId1" Type="http://x/image" Target="../media/1.png"/>` +
			`<Relationship Id="rId2" Type="http://x/image" Target="http://evil/x.png" TargetMode="External"/><Relationship Id="rId3" Type="y/z" Target="/../../top.xml"/></Relationships>`,
	})
	n, err := f.XML("PPT/a.xml")
	if err != nil || n.Attr("id") != "5" || n.RID("id") != "rId1" || n.Kid("old").Int("v", 0) != 1 || n.Kid("new") != nil || n.Kid("t").Text != " Đại học " || n.Kid("a", "b").Kid("c").Val() != "" {
		t.Fatalf("%v %+v", err, n)
	}
	rels, err := f.Rels("ppt/a.xml")
	if err != nil || len(rels) != 2 || rels["rId1"] != (Rel{"image", "media/1.png"}) || rels["rId3"].Target != "top.xml" {
		t.Fatalf("%v %v", err, rels)
	}
}

func TestBounds(t *testing.T) {
	f := pack(t, map[string]string{"deep": strings.Repeat("<a>", 1e6), "open": "<a><b></b>", "cut": "<a", "end": "</a>", "none": ""})
	if _, err := f.XML("deep"); !errors.Is(err, ErrTooBig) {
		t.Error(err)
	}
	for _, name := range []string{"open", "cut", "end", "none"} {
		if _, err := f.XML(name); !errors.Is(err, ErrBroken) {
			t.Error(name, err)
		}
	}
	f.room = 100
	if _, err := f.Part("deep"); !errors.Is(err, ErrTooBig) {
		t.Error(err)
	}
}

func TestColor(t *testing.T) {
	theme, err := ReadTheme(pack(t, nil), "none")
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{
		`<a><srgbClr val="ff0000"/></a>`:                                                  "FF0000",
		`<schemeClr val="tx1"><lumMod val="50000"/><lumOff val="50000"/></schemeClr>`:     "808080",
		`<schemeClr val="accent1"><lumMod val="75000"/></schemeClr>`:                      "2F5597",
		`<schemeClr val="accent1"><lumMod val="40000"/><lumOff val="60000"/></schemeClr>`: "B4C7E7",
		`<prstClr val="dkBlue"/>`:                                                         "00008B",
		`<srgbClr val="zz"/>`:                                                             "",
	} {
		n, err := pack(t, map[string]string{"x": text}).XML("x")
		if err != nil {
			t.Fatal(err)
		}
		if got, _, _ := theme.Color(n, nil, ""); got != want {
			t.Errorf("%s: %s, want %s", text, got, want)
		}
	}
}

// A part that holds an AlternateContent between its elements is read in work
// that grows with its size, not with its square.
func TestManyAlternateContent(t *testing.T) {
	const n = 100000
	var b strings.Builder
	b.WriteString("<root>")
	for range n {
		b.WriteString("<sp/><AlternateContent/>")
	}
	b.WriteString("</root>")
	f := pack(t, map[string]string{"a.xml": b.String()})
	start := time.Now()
	node, err := f.XML("a.xml")
	if err != nil || node == nil || len(node.Kids) != n {
		t.Fatalf("%v %d children", err, len(node.Kids))
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("%d elements with an AlternateContent between them took %v", n, d)
	}
}
