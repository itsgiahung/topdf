package msppt

import (
	"bytes"
	"encoding/binary"
	"github.com/itsgiahung/topdf/internal/odraw"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/itsgiahung/topdf/internal/cfb"
)

var le = binary.LittleEndian

// TestInnerNoPanic calls the inner reading functions directly, without the
// recover that ToPptx wraps around them.
func TestInnerNoPanic(t *testing.T) {
	good := fixture(t, "visual_bullet_font.ppt")
	streams, err := cfb.Streams(good)
	if err != nil {
		t.Fatal(err)
	}
	doc := streams["powerpoint document"]

	random := rand.New(rand.NewPCG(9, 4))
	for range 200 {
		bad := bytes.Clone(doc)
		for range 1 + random.IntN(10) {
			bad[random.IntN(len(bad))] = byte(random.Uint32())
		}
		// split() breaks the stream into records.
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("split panicked: %v", r)
				}
			}()
			_ = split(bad)
		}()
		// ppt.read() parses the whole presentation.
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("read panicked: %v", r)
				}
			}()
			p := &ppt{stream: bad, props: map[int]int{}, masters: map[int][]masterStyle{}, images: map[int]image{}}
			_ = p.read()
		}()
	}
}

// TestInnerSlow checks that inner functions do not take too long.
func TestInnerSlow(t *testing.T) {
	// A stream of nested containers, each holding the next.
	record := func(typ int, body []byte) []byte {
		d := make([]byte, 8+len(body))
		d[0] = 0x0F // version 15 = container
		d[2] = byte(typ)
		d[3] = byte(typ >> 8)
		le.PutUint32(d[4:], uint32(len(body)))
		copy(d[8:], body)
		return d
	}
	stream := record(1000, nil) // document
	for range 100 {
		stream = record(1000, stream)
	}
	start := time.Now()
	func() {
		defer func() { recover() }()
		p := &ppt{stream: stream, props: map[int]int{}, masters: map[int][]masterStyle{}, images: map[int]image{}}
		_ = p.read()
	}()
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("read took %v", took)
	}
}

func TestTextShapeGeometry(t *testing.T) {
	if got := adjustments(61, map[int]int{327: int(uint32(0xffffee6d)), 328: 13500}); got[0] != -70829 || got[1] != 12500 {
		t.Fatal(got)
	}
	page := slide{boxes: []textBox{{content: textContent{}, preset: "rect",
		path: &odraw.Path{Steps: []odraw.Step{{Op: 'M'}, {Op: 'L', Pts: [3][2]int{{9, 9}}}}, Width: 10, Height: 10}}}}
	p := &ppt{}
	if out := p.slideXML(page, 1, "", nil); !strings.Contains(out, "<a:custGeom>") {
		t.Fatal(out)
	}
}

func TestArraySizesWithoutHeader(t *testing.T) {
	le := binary.LittleEndian
	var body []byte
	for _, p := range []struct{ id, size int }{{0x8146, 4}, {0x8145, 8}} {
		body = le.AppendUint32(le.AppendUint16(body, uint16(p.id)), uint32(p.size))
	}
	body = append(body, 2, 0, 2, 0, 2, 0, 0, 0x40, 1, 0)
	body = append(body, 2, 0, 2, 0, 0xF0, 0xFF, 1, 0, 2, 0, 3, 0, 4, 0)
	complex := odraw.Complex(odraw.Record{Instance: 2, Body: body})
	if path := odraw.Freeform(map[int]int{}, complex); path == nil || path.Steps[1].Pts[0] != [2]int{3, 4} {
		t.Fatal(complex)
	}
}

func TestAutoNumber(t *testing.T) {
	atom := []byte{0, 0, 0xAC, 0x0F, 10, 0, 0, 0, 0, 0, 0, 3, 1, 0, 3, 0, 2, 0}
	wrap := func(head []byte, body []byte) []byte {
		return append(binary.LittleEndian.AppendUint32(head, uint32(len(body))), body...)
	}
	data := wrap([]byte{0x0F, 0, 0x11, 0xF0}, wrap([]byte{0, 0, 0x8B, 0x13}, atom))
	p := &ppt{}
	if got := p.autoNumber(record{body: append(data, atom...)}); len(got) != 1 || got[0] != `type="arabicPeriod" startAt="2"` {
		t.Fatal(got)
	}
}

func TestTurnedBox(t *testing.T) {
	b := box{0, 0, 100, 20}
	for _, turn := range []int{2700000, 5400000, -2700000 - 5400000, 16200000} {
		if got := xfrmBox(b, turn); got.width != 20 {
			t.Error(turn, got)
		}
	}
	for _, turn := range []int{0, 2699999, 8100000, 10800000} {
		if got := xfrmBox(b, turn); got != b {
			t.Error(turn, got)
		}
	}
}

func TestGradientAndGlass(t *testing.T) {
	p := &ppt{}
	got := p.gradientOrGlass(map[int]int{384: 7, 395: int(uint32(0xFEF20000))}, "FF0000", "0000FF")
	if !strings.Contains(got, `ang="0"`) || strings.Index(got, "FF0000") > strings.Index(got, "0000FF") {
		t.Error(got)
	}
	if got := p.gradientOrGlass(map[int]int{386: 0x8000}, "FF0000", ""); !strings.Contains(got, `<a:alpha val="50000"/>`) {
		t.Error(got)
	}
}

// A sign outside the basic plane counts twice in the lengths of the runs.
func TestRunsAfterEmoji(t *testing.T) {
	le := binary.LittleEndian
	style := le.AppendUint32(nil, 6)
	style = append(style, 0, 0, 0, 0, 0, 0)
	for _, run := range [][2]uint32{{3, 0}, {3, 1}} { // plain, then bold
		style = le.AppendUint32(le.AppendUint32(style, run[0]), run[1])
		if run[1] != 0 {
			style = le.AppendUint16(style, 1)
		}
	}
	got := (&ppt{}).styleText("a😀bc", style, nil, 0, [5]rule{}, num{}, nil)
	if len(got.runs) != 2 || got.runs[0].text != "a😀" || got.runs[1].text != "bc" {
		t.Fatalf("%+v", got.runs)
	}
}

func TestGroupsInGroups(t *testing.T) {
	var body []byte
	for range 3000 { // short records cost next to no work
		body = append(binary.LittleEndian.AppendUint32([]byte{0x0F, 0, 0x02, 0xF0}, uint32(len(body))), body...)
	}
	r := split(body)[0]
	p := &ppt{}
	deepest := 0
	p.shapes(r, nil, func(record, *groupSpace) { deepest = max(deepest, p.depth) })
	if p.depth != 0 || deepest > 65 {
		t.Errorf("depth %d, %d at most", p.depth, deepest)
	}
}
