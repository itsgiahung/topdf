package topdf

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Damaged copies of the test files must be refused or read, never hang or
// crash. The damage is the same on every run.
func TestDamagedFiles(t *testing.T) {
	var files []string
	for _, pattern := range []string{"testdata/features/features.*", "testdata/*.*", "docs/samples/*.*"} {
		found, _ := filepath.Glob(pattern)
		for _, name := range found {
			switch filepath.Ext(name) {
			case ".doc", ".docx", ".rtf", ".odt", ".xls", ".xlsx", ".ods", ".ppt", ".pptx", ".odp":
				files = append(files, name)
			}
		}
	}
	if len(files) < 10 {
		t.Fatal("too few files")
	}
	rounds := 150
	if testing.Short() {
		rounds = 10
	}
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		r := rand.New(rand.NewPCG(1, 2))
		for i := range rounds {
			bad := damage(r, data)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			start := time.Now()
			_, err := toDocx(ctx, bad, Options{})
			cancel()
			if took := time.Since(start); took > 10*time.Second {
				t.Errorf("%s round %d took %v", name, i, took)
			}
			if err != nil && strings.HasPrefix(err.Error(), "damaged file:") {
				t.Logf("%s round %d: %v", name, i, err)
			}
		}
	}
}

// damage cuts or scribbles on the file, or on one part of it if it is a zip.
func damage(r *rand.Rand, data []byte) []byte {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return scribble(r, data)
	}
	hit := r.IntN(len(z.File))
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for i, f := range z.File {
		in, err := f.Open()
		if err != nil {
			continue
		}
		part, _ := io.ReadAll(in)
		in.Close()
		if i == hit {
			part = scribble(r, part)
		}
		to, err := w.Create(f.Name)
		if err == nil {
			to.Write(part)
		}
	}
	w.Close()
	return out.Bytes()
}

func scribble(r *rand.Rand, data []byte) []byte {
	out := bytes.Clone(data)
	if len(out) < 16 {
		return out
	}
	switch r.IntN(4) {
	case 0: // cut short
		return out[:r.IntN(len(out))]
	case 1: // large numbers where sizes and counts may be
		for range 1 + r.IntN(8) {
			at := r.IntN(len(out) - 4)
			copy(out[at:], []byte{0xFF, 0xFF, 0xFF, 0x7F})
		}
	case 2: // digits in XML turned huge or negative
		for range 1 + r.IntN(8) {
			at := r.IntN(len(out) - 4)
			if n := bytes.IndexByte(out[at:], '"'); n >= 0 && at+n+2 < len(out) {
				copy(out[at+n+1:], "-9")
			}
		}
	default:
		for range 1 + r.IntN(64) {
			out[r.IntN(len(out))] = byte(r.Uint32())
		}
	}
	return out
}
