package msppt

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// fixture reads one of the test files.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// unzip opens the .pptx and gives its parts by name.
func unzip(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[f.Name] = b
	}
	return parts
}

// checkPackage verifies that every XML part parses, every relationship target
// exists, and every part has a content type.
func checkPackage(t *testing.T, parts map[string][]byte) {
	t.Helper()

	// Every XML part parses.
	for name, body := range parts {
		if !strings.HasSuffix(name, ".xml") && !strings.HasSuffix(name, ".rels") {
			continue
		}
		for d := xml.NewDecoder(bytes.NewReader(body)); ; {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Errorf("%s: %v", name, err)
				break
			}
		}
	}

	// Every part has a content type.
	types := string(parts["[Content_Types].xml"])
	defaults := map[string]bool{}
	overrides := map[string]bool{}
	for _, line := range strings.Split(types, "<") {
		if strings.HasPrefix(line, "Default ") {
			if at := strings.Index(line, `Extension="`); at >= 0 {
				ext := line[at+11:]
				if end := strings.Index(ext, `"`); end >= 0 {
					defaults[ext[:end]] = true
				}
			}
		}
		if strings.HasPrefix(line, "Override ") {
			if at := strings.Index(line, `PartName="`); at >= 0 {
				part := line[at+10:]
				if end := strings.Index(part, `"`); end >= 0 {
					overrides[strings.TrimPrefix(part[:end], "/")] = true
				}
			}
		}
	}
	for name := range parts {
		if name == "[Content_Types].xml" {
			continue
		}
		ext := path.Ext(name)
		if len(ext) > 0 {
			ext = ext[1:]
		}
		if !defaults[ext] && !overrides[name] {
			t.Errorf("%s has no content type", name)
		}
	}

	// Every relationship target exists in the package.
	for name, body := range parts {
		if !strings.HasSuffix(name, ".rels") {
			continue
		}
		dir := path.Dir(name)
		base := path.Base(name)
		source := path.Join(path.Dir(dir), strings.TrimSuffix(base, ".rels"))
		sourceDir := path.Dir(source)
		for d := xml.NewDecoder(bytes.NewReader(body)); ; {
			tok, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				break
			}
			start, ok := tok.(xml.StartElement)
			if !ok || start.Name.Local != "Relationship" {
				continue
			}
			target, external := "", false
			for _, a := range start.Attr {
				switch a.Name.Local {
				case "Target":
					target = a.Value
				case "TargetMode":
					external = a.Value == "External"
				}
			}
			if external || target == "" {
				continue
			}
			resolved := target
			if !strings.HasPrefix(resolved, "/") {
				resolved = path.Join(sourceDir, resolved)
			}
			resolved = strings.TrimPrefix(path.Clean(resolved), "/")
			if _, ok := parts[resolved]; !ok {
				t.Errorf("%s: target %q resolves to %q, not in the package", name, target, resolved)
			}
		}
	}
}

var fixtures = []string{
	"visual_bullet_font.ppt",
	"visual_table.ppt",
}

// TestFixturesConvert checks that every fixture converts and the result is a
// well-formed package.
func TestFixturesConvert(t *testing.T) {
	for _, name := range fixtures {
		t.Run(name, func(t *testing.T) {
			pptx, err := ToPptx(fixture(t, name))
			if err != nil {
				t.Fatal(err)
			}
			parts := unzip(t, pptx)
			checkPackage(t, parts)
		})
	}
}

// TestBulletFontContent checks visual_bullet_font.ppt: one slide of the
// standard 10x7.5 inch size, with three bullet points in Wingdings.
func TestBulletFontContent(t *testing.T) {
	pptx, err := ToPptx(fixture(t, "visual_bullet_font.ppt"))
	if err != nil {
		t.Fatal(err)
	}
	parts := unzip(t, pptx)

	// The presentation gives the slide size: 9144000 x 6858000 EMU (10 x 7.5 in).
	pres := string(parts["ppt/presentation.xml"])
	if !strings.Contains(pres, `cx="9144000" cy="6858000"`) {
		t.Errorf("slide size missing: %s", pres)
	}

	slide := string(parts["ppt/slides/slide1.xml"])
	for _, want := range []string{
		"Major item",
		"Minor item",
		"Second major",
		`<a:buFont typeface="Wingdings"/>`,
		`<a:buChar char="w"/>`,
		`<a:buChar char="n"/>`,
		`val="6F89F7"`, // bullet colour of the major items
		`val="40458C"`, // bullet colour of the minor item
		`sz="3000"`,    // 30 pt text
		`typeface="Arial"`,
		`<a:srgbClr val="FFFFFF"/>`, // white background
	} {
		if !strings.Contains(slide, want) {
			t.Errorf("slide: %s missing", want)
		}
	}
}

// TestTableContent checks visual_table.ppt: a table drawn as lines and text
// boxes, with the cell texts R1C1 to R3C3.
func TestTableContent(t *testing.T) {
	pptx, err := ToPptx(fixture(t, "visual_table.ppt"))
	if err != nil {
		t.Fatal(err)
	}
	parts := unzip(t, pptx)

	slide := string(parts["ppt/slides/slide1.xml"])
	for _, want := range []string{
		"R1C1", "R1C2", "R1C3",
		"R2C1", "R2C2", "R2C3",
		"R3C1", "R3C2", "R3C3",
		"Table fixture",
		`prst="line"`,  // the table's grid lines
		`val="F7EBDE"`, // the fill of some cells
		"等线",           // the font of the cell text
		`sz="1800"`,    // 18 pt
		`b="1"`,        // the header row is bold
	} {
		if !strings.Contains(slide, want) {
			t.Errorf("slide: %s missing", want)
		}
	}
}

// TestPassword patches the Current User stream to look encrypted and expects
// ErrPassword. The check is on bytes 12 to 15 of that stream.
func TestPassword(t *testing.T) {
	data := fixture(t, "visual_bullet_font.ppt")
	streams, err := cfb.Streams(data)
	if err != nil {
		t.Fatal(err)
	}
	user := streams["current user"]
	if user == nil {
		t.Fatal("no current user stream")
	}
	if len(user) < 16 {
		t.Fatal("current user stream too short")
	}
	// Find the stream in the file and patch bytes 12-15 to the encryption
	// signature.
	at := bytes.Index(data, user[:min(64, len(user))])
	if at < 0 {
		t.Fatal("current user stream not found in the file")
	}
	patched := bytes.Clone(data)
	copy(patched[at+12:], "\xdf\xc4\xd1\xf3")
	if _, err := ToPptx(patched); !errors.Is(err, ErrPassword) {
		t.Errorf("got %v, want ErrPassword", err)
	}
}

// TestBrokenFiles cuts the fixture at many lengths and corrupts random bytes;
// none may panic or take over 5 seconds.
func TestBrokenFiles(t *testing.T) {
	good := fixture(t, "visual_bullet_font.ppt")

	// Cut at 60 lengths.
	for i := 0; i < 60; i++ {
		n := i * len(good) / 60
		_, _ = ToPptx(good[:n])
	}

	// 400 random corruptions, in the whole file and inside the main stream.
	random := rand.New(rand.NewPCG(5, 2))
	streams, err := cfb.Streams(good)
	if err != nil {
		t.Fatal(err)
	}
	doc := streams["powerpoint document"]
	docAt := bytes.Index(good, doc[:min(64, len(doc))])

	for range 400 {
		bad := bytes.Clone(good)
		for range 1 + random.IntN(20) {
			if random.IntN(2) == 0 || docAt < 0 {
				bad[random.IntN(len(bad))] = byte(random.Uint32())
			} else {
				bad[docAt+random.IntN(len(doc))] = byte(random.Uint32())
			}
		}
		start := time.Now()
		_, _ = ToPptx(bad)
		if took := time.Since(start); took > 5*time.Second {
			t.Fatalf("took %v", took)
		}
	}
}

// TestGarbage gives ToPptx inputs that are not PowerPoint files at all.
func TestGarbage(t *testing.T) {
	for _, data := range [][]byte{
		nil,
		{},
		[]byte("hello"),
		make([]byte, 512),
		[]byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"), // CFB signature alone
	} {
		if _, err := ToPptx(data); err == nil {
			t.Errorf("no error for %d bytes", len(data))
		}
	}
}

// TestPersistCycle builds a stream where the UserEditAtom chain loops; the
// read must stop, not hang.
func TestPersistCycle(t *testing.T) {
	// This exercises the chain-following code in record.go. Building a full
	// CFB container in code is heavy; instead give ToPptx a CFB file whose
	// "powerpoint document" stream has a UserEditAtom that points to itself.
	// The simplest way is to take a fixture and corrupt the offset.
	data := fixture(t, "visual_bullet_font.ppt")
	streams, err := cfb.Streams(data)
	if err != nil {
		t.Fatal(err)
	}
	doc := streams["powerpoint document"]
	docAt := bytes.Index(data, doc[:min(64, len(doc))])
	if docAt < 0 {
		t.Fatal("document stream not found")
	}
	// Find a UserEditAtom record (type 4085 = 0x0FF5) in the stream and make
	// its "previous edit" offset point to itself.
	// Record header: 2 bytes options, 2 bytes type, 4 bytes length.
	for i := 0; i+8 < len(doc); i++ {
		if doc[i+2] == 0xF5 && doc[i+3] == 0x0F {
			size := int(doc[i+4]) | int(doc[i+5])<<8 | int(doc[i+6])<<16 | int(doc[i+7])<<24
			if size == 28 || size == 32 {
				// The "previous edit" offset is at body offset 8.
				bodyAt := docAt + i + 8
				if bodyAt+12 < len(data) {
					patched := bytes.Clone(data)
					// Point the previous-edit offset back to this record.
					off := uint32(i)
					patched[bodyAt+8] = byte(off)
					patched[bodyAt+9] = byte(off >> 8)
					patched[bodyAt+10] = byte(off >> 16)
					patched[bodyAt+11] = byte(off >> 24)
					start := time.Now()
					_, _ = ToPptx(patched)
					if took := time.Since(start); took > 5*time.Second {
						t.Errorf("cycle took %v", took)
					}
				}
				break
			}
		}
	}
}
