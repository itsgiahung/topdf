package docxpdf

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

func TestCacheSurvivesDamage(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the folder is chosen by a variable only there")
	}
	home := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", home)
	old := filepath.Join(home, "opencapt-topdf", "earlier")
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	month := time.Now().AddDate(0, -2, 0)
	if err := os.Chtimes(old, month, month); err != nil {
		t.Fatal(err)
	}
	run := func() {
		t.Helper()
		p, err := prepare()
		if err != nil {
			t.Fatal(err)
		}
		if err := p.runtime.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	files := func() (out []string) {
		_ = filepath.WalkDir(home, func(path string, d fs.DirEntry, _ error) error {
			if !d.IsDir() {
				out = append(out, path)
			}
			return nil
		})
		return out
	}
	run()
	if len(files()) != 1 {
		t.Fatalf("kept %q, want one file", files())
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the folder of an earlier version is still there")
	}
	run()
	if err := os.WriteFile(files()[0], []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	run()
	t.Setenv("XDG_CACHE_HOME", "/proc/none")
	run()
}

func TestFontNames(t *testing.T) {
	var got []string
	fontNames([]byte(`<w:rFonts w:ascii="Arial" w:cs="Đông"/><w:sym w:font="Wingdings" w:char="F0FE"/><a:latin typeface=""/><x font="`), func(name string) { got = append(got, name) }, `ascii="`, `cs="`, `typeface="`, `font="`)
	if want := []string{"arial", "đông", "wingdings"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A Chinese font of 20 MB is only loaded for a document that has Chinese in it.
func TestEasternFontOnlyWhenUsed(t *testing.T) {
	for text, want := range map[string]bool{"Người Việt “ngoặc” → ①": false, "Người 中文": true} {
		var d ooxml.Docx
		d.Body.WriteString(`<w:p><w:r><w:rPr><w:rFonts w:ascii="Arial" w:eastAsia="Noto Serif SC"/></w:rPr><w:t>` + text + `</w:t></w:r></w:p>`)
		docx, err := d.Bytes(nil)
		if err != nil {
			t.Fatal(err)
		}
		names, _, _, _, _ := asks(docx)
		if got := slices.Contains(names, "noto serif sc"); got != want {
			t.Errorf("%s: %v", text, got)
		}
	}
}
