package rtfdocx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"math/rand"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// sample uses most of what the reader knows, so cutting it anywhere is a fair
// test of what a stranger may send.
const sample = `{\rtf1\ansi\ansicpg1252\deff1{\fonttbl{\f0\froman\fcharset0 Times New Roman;}` +
	`{\f1\fswiss\fcharset2 Symbol;}}{\colortbl;\red255\green0\blue0;\red0\green0\blue255;}` +
	`{\stylesheet{\s0\snext0 Normal;}{\s1\sbasedon0\snext1\fs36\b Big;}}` +
	`\paperw11906\paperh16838\margl1134\margr1134\pard\plain\s1\qc\fs36\b Title\par` +
	`\pard\plain\fs24 some \i italic\i0 and \u233? letters\par` +
	`{\header\pard\plain\qc top of the page\par}` +
	`\pard\trowd\trql\cellx2000\cellx4000 a\cell b\cell\row` +
	`\pard{\listtext\pard\plain 1.\tab}\pard\fi-283\li567 item\par` +
	`{\pict\pngblip\picwgoal1440\pichgoal720 89504e470d0a1a0a0000000d49484452}` +
	`\pard text {\field{\*\fldinst PAGE}{\*\fldrslt 1}} {\field{\*\fldinst AUTHOR}{\*\fldrslt me}} end\par` +
	`\sect\sectd\landscape\pard next page\par}`

const limit = 5 * time.Second

// check converts and reports a panic, a wrong error, or too long a wait.
func check(t *testing.T, in []byte, what string) {
	t.Helper()
	start := time.Now()
	out, err := ToDocx(in)
	if took := time.Since(start); took > limit {
		t.Fatalf("%s took %v", what, took)
	}
	if err != nil {
		if err != ooxml.ErrBroken && err != ooxml.ErrTooBig {
			t.Fatalf("%s gave %v, which is neither ErrBroken nor ErrTooBig", what, err)
		}
		return
	}
	if len(out) == 0 {
		t.Fatalf("%s gave nothing and no error", what)
	}
}

func TestEveryCut(t *testing.T) {
	for n := 0; n <= len(sample); n++ {
		check(t, []byte(sample[:n]), "a file cut short")
	}
}

func TestCorrupt(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 300; i++ {
		b := []byte(sample)
		switch i % 3 {
		case 0:
			for k := 0; k < 1+rng.Intn(8); k++ {
				b[rng.Intn(len(b))] = byte(rng.Intn(256))
			}
		case 1:
			a := rng.Intn(len(b))
			b = append(b[:a], b[min(len(b), a+rng.Intn(64)):]...)
		case 2:
			a := rng.Intn(len(b))
			piece := append([]byte(nil), b[a:min(len(b), a+rng.Intn(64))]...)
			b = append(b[:a], append(piece, b[a:]...)...)
		}
		check(t, b, "a damaged file")
	}
}

func TestBounds(t *testing.T) {
	// Groups inside groups.
	deep := `{\rtf1\ansi` + strings.Repeat("{", 300) + "x" + strings.Repeat("}", 300) + "}"
	if _, err := ToDocx([]byte(deep)); err != ooxml.ErrBroken {
		t.Errorf("300 groups inside groups gave %v, want ErrBroken", err)
	}
	// Tokens: far more control words than any real file.
	many := `{\rtf1\ansi` + strings.Repeat(`\b `, maxTokens) + "}"
	if _, err := ToDocx([]byte(many)); err != ooxml.ErrTooBig {
		t.Errorf("%d control words gave %v, want ErrTooBig", maxTokens, err)
	}
	// Cells in one row: the rest are dropped, the file still prints.
	row := `{\rtf1\ansi\pard\trowd` + strings.Repeat(`\cellx100 `, 400) + `a\cell\cell\row}`
	got := body(t, convert(t, row))
	if n := strings.Count(got, "<w:tc>"); n > maxCells {
		t.Errorf("%d cells in a row, want at most %d", n, maxCells)
	}
}

// A small file must not make a large document out of what it says once.
func TestBombs(t *testing.T) {
	tabs := `{\rtf1\pard` + strings.Repeat(`\tx100`, 5000)
	for name, file := range map[string]string{
		"tabs":       tabs + strings.Repeat(`\par`, 1000000) + "}",
		"rows":       `{\rtf1\trowd` + strings.Repeat(`\clbrdrt\brdrs\clvertalc\cellx1`, 128) + strings.Repeat(`\cell\row`, 500000) + "}",
		"steps":      `{\rtf1` + strings.Repeat(`\trowd\trleft-9\cellx5000\cellx9999\cell\row`, 170000) + "}",
		"never ends": strings.Repeat(`{\rtf1`, 200) + strings.Repeat(`\intbl\itap8 x\nestcell`, 300000),
		"headers":    `{\rtf1` + strings.Repeat(`{\header x}\sect`, 200000) + "}",
		"notes":      `{\rtf1` + strings.Repeat(`{\footnote `, 200) + strings.Repeat(`x\par`, 200000),
	} {
		start := time.Now()
		check(t, []byte(file), name)
		if d := time.Since(start); d > 20*time.Second {
			t.Errorf("%s took %v", name, d)
		}
	}
}

func TestNoAddresses(t *testing.T) {
	// A hyperlink field must not leave an address that a reader would fetch.
	docx := convert(t, `{\rtf1\ansi\pard {\field{\*\fldinst HYPERLINK "http://example.com/x"}`+
		`{\*\fldrslt see here}} and {\*\bkmkstart http://example.com/y}more{\*\bkmkend x}\par}`)
	if strings.Contains(string(docx), "example.com") {
		t.Error("an address from the file reached the result")
	}
}

func TestResultParts(t *testing.T) {
	docx := convert(t, sample)
	r, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatalf("the result is not a zip: %v", err)
	}
	have := map[string]bool{}
	for _, f := range r.File {
		have[strings.ToLower(f.Name)] = true
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		if !strings.HasSuffix(f.Name, ".xml") && !strings.HasSuffix(f.Name, ".rels") {
			continue
		}
		d := xml.NewDecoder(bytes.NewReader(data))
		for {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s does not parse: %v", f.Name, err)
			}
		}
	}
	// Every relationship names a part that is there.
	for _, f := range r.File {
		if !strings.HasSuffix(f.Name, ".rels") {
			continue
		}
		dir := path.Dir(path.Dir(f.Name))
		content := part(t, docx, f.Name)
		if content == "" {
			continue
		}
		d := xml.NewDecoder(strings.NewReader(content))
		for {
			tok, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%s does not parse: %v", f.Name, err)
			}
			se, ok := tok.(xml.StartElement)
			if !ok || se.Name.Local != "Relationship" {
				continue
			}
			var target, mode string
			for _, a := range se.Attr {
				switch a.Name.Local {
				case "Target":
					target = a.Value
				case "TargetMode":
					mode = a.Value
				}
			}
			if mode == "External" {
				t.Errorf("%s: %q leads outside the file", f.Name, target)
			}
			if target == "" || strings.HasPrefix(target, "/") {
				t.Errorf("%s: %q is not a part of the file", f.Name, target)
				continue
			}
			name := strings.ToLower(path.Join(dir, target))
			if !have[name] {
				t.Errorf("%s: %q has no part %s", f.Name, target, name)
			}
		}
	}
}
