package msppt

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func wide(s string) []byte {
	var out []byte
	for _, u := range utf16.Encode([]rune(s + "\x00")) {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

func TestSmallHelpers(t *testing.T) {
	if got := legacyPattern(nil); got != "" {
		t.Error(got)
	}
	for name, want := range fillPatterns {
		if got := legacyPattern(map[int][]byte{391: wide(" " + name)}); got != want {
			t.Errorf("pattern %q = %q, want %q", name, got, want)
		}
		break
	}
	double := matrix{2, 0, 0, 2, 0, 0}
	move := matrix{1, 0, 0, 1, 5, 7}
	if got := compose(double, move); got != (matrix{2, 0, 0, 2, 10, 14}) {
		t.Error(got)
	}
	space := &groupSpace{coordRight: 100, coordBottom: 100, absLeft: 10, absTop: 20, absRight: 210, absBottom: 120}
	if got := space.matrix(); got != (matrix{2, 0, 0, 1, 10, 20}) {
		t.Error(got)
	}
	// A turned group stretched much more one way than the other keeps the
	// shape's own proportions.
	turned := &groupSpace{known: true, m: matrix{0, 10, -1, 0, 0, 0}, coordRight: 100, coordBottom: 100}
	got := transformBoxInSpace([4]int{0, 0, 40, 40}, turned, 1)
	if math.Abs(float64(got.width-got.height)) > 1 {
		t.Errorf("a square became %d by %d", got.width, got.height)
	}
	if !centred(&textContent{aligns: []string{"ctr", "ctr"}}) || centred(&textContent{}) {
		t.Error("centred")
	}
	if !rightAligned(&textContent{aligns: []string{"r"}}) || rightAligned(&textContent{aligns: []string{"r", "l"}}) {
		t.Error("right aligned")
	}
	one := unwrappedWidth(&textContent{text: "abc", runs: []run{{text: "abc"}}})
	two := unwrappedWidth(&textContent{text: "abc\rabc", runs: []run{{text: "abc\rabc"}}})
	if one != two || one <= 0 {
		t.Errorf("widest line %d and %d", one, two)
	}
	if got := fieldValue("slidenum", 4); got != "4" {
		t.Error(got)
	}
	today := time.Now().Format("02/01/2006")
	for _, field := range []string{"datetime1", "something"} {
		if got := fieldValue(field, 1); got != today {
			t.Errorf("%s = %s", field, got)
		}
	}
}

func TestBackgrounds(t *testing.T) {
	for _, c := range []struct {
		b     background
		image string
		want  []string
	}{
		{image: "rId3", want: []string{`r:embed="rId3"`}},
		{b: background{color: "FF0000", end: "0000FF", gradient: 7}, want: []string{`pos="50000"`, `ang="2700000"`}},
		{b: background{color: "FF0000", end: "0000FF", angle: 90}, want: []string{`ang="90"`}},
		{b: background{color: "00FF00"}, want: []string{`<a:solidFill><a:srgbClr val="00FF00"/>`}},
	} {
		got := backgroundXML(c.b, c.image)
		for _, s := range c.want {
			if !strings.Contains(got, s) {
				t.Errorf("no %s in %s", s, got)
			}
		}
	}
	if backgroundXML(background{}, "") != "" {
		t.Error("a background from nothing")
	}
}

// Without the pointer in the current-user record, the last edit is searched for.
func TestLastEdit(t *testing.T) {
	stream := make([]byte, 16)
	stream = append(stream, 0, 0, 0xF5, 0x0F, 28, 0, 0, 0)
	stream = append(stream, make([]byte, 28)...)
	if got := (&ppt{stream: stream}).lastEdit(); got != 16 {
		t.Error(got)
	}
	user := make([]byte, 20)
	user[16] = 8
	if got := (&ppt{stream: stream, user: user}).lastEdit(); got != 8 {
		t.Error(got)
	}
}

// WordArt is read as a box of its words, sized to fit.
func TestWordArt(t *testing.T) {
	record := func(ver, inst, kind int, body []byte) []byte {
		out := binary.LittleEndian.AppendUint16(nil, uint16(ver|inst<<4))
		out = binary.LittleEndian.AppendUint16(out, uint16(kind))
		return append(binary.LittleEndian.AppendUint32(out, uint32(len(body))), body...)
	}
	words := wide("Chuc mung\r\nnam moi")
	var props []byte
	for _, p := range [][2]int{{192 | 0x8000 | 0x4000, len(words)}, {255, 0x30}} {
		props = binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint16(props, uint16(p[0])), uint32(p[1]))
	}
	body := append(record(2, 136, rtSpShape, make([]byte, 8)), record(3, 2, rtFopt, append(props, words...))...)
	got, ok := (&ppt{}).wordArt(split(record(15, 0, 0xF004, body))[0], 0, &groupSpace{})
	if !ok || got.content.text != "Chuc mung\rnam moi" || len(got.content.aligns) != 2 {
		t.Fatalf("%v %+v", ok, got.content)
	}
	if r := got.content.runs[0]; r.size < 1 || r.bold != onOff(true) || r.italic != onOff(true) {
		t.Errorf("%+v", r)
	}
	for _, bad := range [][]byte{nil, record(2, 1, rtSpShape, make([]byte, 8)), record(2, 136, rtSpShape, make([]byte, 8))} {
		if _, ok := (&ppt{}).wordArt(split(record(15, 0, 0xF004, bad))[0], 0, &groupSpace{}); ok {
			t.Error("words from nothing")
		}
	}
}
