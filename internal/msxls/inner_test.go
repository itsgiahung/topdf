package msxls

import (
	"bytes"
	"image"
	"image/png"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"
)

// TestInnerNoPanic calls the inner reading functions directly, without the
// recover that ToXlsx wraps around them. A panic here is a bug even though
// ToXlsx would catch it.
func TestInnerNoPanic(t *testing.T) {
	good := fixture(t, "WithChart.xls")
	streams, err := findStreams(good)
	if err != nil {
		t.Fatal(err)
	}
	wb := streams["workbook"]

	random := rand.New(rand.NewPCG(9, 4))
	for range 200 {
		bad := bytes.Clone(wb)
		for range 1 + random.IntN(10) {
			bad[random.IntN(len(bad))] = byte(random.Uint32())
		}
		// records() splits the stream; it must not panic.
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("records panicked: %v", r)
				}
			}()
			_ = records(bad)
		}()
		// workbook() extracts the stream; it must not panic.
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("workbook panicked: %v", r)
				}
			}()
			_ = workbook(bad)
		}()
		// book.read() parses the records; it must not panic.
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("read panicked: %v", r)
				}
			}()
			b := &book{stream: bad}
			_ = b.read()
		}()
	}
}

// TestInnerSlow checks that inner functions do not take too long on crafted
// input.
func TestInnerSlow(t *testing.T) {
	// A stream that is all CONTINUE records, which the SST reader follows.
	stream := buildStream(
		bofRecord(0x0600),
		recordOf(recSST, make([]byte, 8)),
	)
	for range 1000 {
		stream = append(stream, recordOf(recContinue, make([]byte, 8192))...)
	}
	start := time.Now()
	func() {
		defer func() { recover() }()
		b := &book{stream: stream}
		_ = b.read()
	}()
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("read took %v", took)
	}
}

// A text over 8224 bytes goes on in CONTINUE records, each with its own flag.
func TestLongText(t *testing.T) {
	head := append([]byte{0x28, 0x23, 0}, bytes.Repeat([]byte("a"), 8221)...) // 9000 letters
	rest := append([]byte{0}, bytes.Repeat([]byte("b"), 779)...)
	got := (&book{biff: 80}).long([]record{{kind: recString, body: head}, {kind: recContinue, body: rest}, {kind: recString, body: head}})
	if len(got) != 9000 || got[8220:8222] != "ab" {
		t.Errorf("%d letters", len(got))
	}
}

func TestPaletteIsRedGreenBlue(t *testing.T) {
	b := &book{palette: map[int]uint32{}}
	b.readPalette([]byte{1, 0, 0x1F, 0x4E, 0x79, 0})
	if got := b.colour(8); got != "FF1F4E79" {
		t.Fatal(got)
	}
}

// A built-in name is one byte that stands for a word, a user's is its own text.
func TestNameText(t *testing.T) {
	b := &book{biff: 80}
	b.readName([]byte{0x20, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 6})
	b.readName([]byte{0, 0, 0, 3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 'T', 'a', 'x'})
	if len(b.names) != 2 || b.names[0].text != "Print_Area" || b.names[1].text != "Tax" {
		t.Fatalf("%+v", b.names)
	}
}

func TestSeriesLabels(t *testing.T) {
	b := &book{palette: map[int]uint32{}}
	got := b.seriesXML(plot{kind: "pie"}, series{labels: 2}, 0)
	if !strings.Contains(got, `<c:showVal val="0"/>`) || !strings.Contains(got, `<c:showPercent val="1"/>`) {
		t.Fatal(got)
	}
}

// Titles of rows and columns are two areas joined by a union.
func TestUnionOfAreas(t *testing.T) {
	b := &book{inside: map[int]bool{0: true}, externs: [][3]int{{0, 0, 0}}, sheets: []*sheet{{name: "A"}}}
	cols := []byte{0x3B, 0, 0, 0, 0, 0xFF, 0xFF, 0, 0, 1, 0} // $A:$B
	rows := []byte{0x3B, 0, 0, 3, 0, 5, 0, 0, 0, 0xFF, 0}    // $4:$6
	tokens := append(append(append([]byte{0x29, 23, 0}, cols...), rows...), 0x10)
	var got []string
	for _, a := range b.readAreas(tokens) {
		got = append(got, a.titles(b))
	}
	if strings.Join(got, ",") != "A!$A:$B,A!$4:$6" {
		t.Fatal(got)
	}
	if n := len(b.readAreas(tokens[:len(tokens)-5])); n != 1 {
		t.Fatal(n)
	}
}

func TestGradient(t *testing.T) {
	b := &book{palette: map[int]uint32{}}
	got := b.gradient(map[int]int{0x180: 7, 0x183: 0xFF0000, 0x18C: 100}, "00FF00")
	for _, want := range []string{`<a:gs pos="0"><a:srgbClr val="00FF00"/>`, `<a:gs pos="100000"><a:srgbClr val="0000FF"/>`, `ang="5400000"`} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
	if b.gradient(map[int]int{}, "00FF00") != "" {
		t.Fatal("a plain fill shades")
	}
}

func TestSecondAxes(t *testing.T) {
	b := &book{palette: map[int]uint32{}, sheets: []*sheet{{name: "A", cells: map[coord]cell{{0, 0}: {kind: 'n', num: 1}}}}}
	values := area{set: true}
	got := b.chartXML(chart{plots: []plot{{kind: "bar"}, {kind: "line", second: true}},
		series: []series{{values: values}, {values: values, group: 1}}})
	for _, want := range []string{`<c:axId val="3"/><c:axId val="4"/></c:lineChart>`, `<c:axPos val="r"/>`, `<c:crosses val="max"/>`} {
		if !strings.Contains(got, want) {
			t.Fatal(want, got)
		}
	}
}

// Excel cuts a large store of pictures into several records of the same kind.
func TestPictureOverRecords(t *testing.T) {
	art := func(kind, instance int, body []byte) []byte {
		out := le.AppendUint16(le.AppendUint16(nil, uint16(instance<<4)), uint16(kind))
		return append(le.AppendUint32(out, uint32(len(body))), body...)
	}
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewGray(image.Rect(0, 0, 40, 40))); err != nil {
		t.Fatal(err)
	}
	blip := art(0xF01E, 0x6E0, append(make([]byte, 17), img.Bytes()...))
	store := art(0xF007, 6, append(make([]byte, 36), blip...))
	cut := len(store) - 20
	place := make([]byte, 18)
	place[10], place[14] = 3, 9
	shape := art(0xF004, 0, append(append(art(0xF00A, 75, make([]byte, 8)),
		art(0xF00B, 1, []byte{0x04, 0x41, 1, 0, 0, 0})...), art(0xF010, 0, place)...))
	file := workbookOf(1, [][]byte{recordOf(recDrawingGroup, store[:cut]), recordOf(recDrawingGroup, store[cut:])},
		recordOf(recDrawing, art(0xF002, 0, shape)))
	xlsx, err := ToXlsx(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(xlsx, []byte("xl/media/image1.png")) {
		t.Error("the picture is lost")
	}
}

func TestShortTextIsNotInTheCodePage(t *testing.T) {
	b := &book{biff: 80, enc: charmap.Windows1258}
	if got, _ := b.text([]byte{1, 0, 0, 0xE3}, 0, 2); got != "ã" {
		t.Errorf("got %q", got)
	}
}
