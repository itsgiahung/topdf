package docxpdf

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/font/sfnt"
)

// The names read alone are those a full parse of the font gives.
func TestFaces(t *testing.T) {
	check := func(path string, data []byte) {
		all, err := sfnt.ParseCollection(data)
		if err != nil {
			return
		}
		got := faces(bytes.NewReader(data))
		if bytes.Contains(data[:min(len(data), 4096)], []byte("CFF2")) {
			if len(got) != 0 {
				t.Errorf("%s: a font that cannot be drawn was listed", path)
			}
			return
		}
		if len(got) != all.NumFonts() {
			t.Errorf("%s: %d fonts, not %d", path, len(got), all.NumFonts())
			return
		}
		for i := range got {
			font, err := all.Font(i)
			if err != nil {
				continue
			}
			name := func(id sfnt.NameID) string {
				s, _ := font.Name(nil, id)
				return strings.ToLower(s)
			}
			style, script := name(sfnt.NameIDSubfamily), name(sfnt.NameIDPostScript)
			slanted := func(s string) bool { return strings.Contains(s, "italic") || strings.Contains(s, "oblique") }
			want := face{name(sfnt.NameIDFamily), strings.Contains(style, "bold") || strings.Contains(script, "-bold"), slanted(style) || slanted(script)}
			if got[i] != want {
				t.Errorf("%s: %+v, not %+v", path, got[i], want)
			}
		}
	}
	for i, data := range builtIn() {
		check("built in "+string(rune('a'+i)), data)
	}
	for _, folder := range folders() {
		filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
			switch strings.ToLower(filepath.Ext(path)) {
			case ".ttf", ".otf", ".ttc", ".otc":
				if data, err := os.ReadFile(path); err == nil && !testing.Short() {
					check(path, data)
				}
			}
			return nil
		})
	}
	// Cut or scribbled fonts give what they can, or nothing.
	whole := builtIn()[0]
	for n := 0; n < len(whole); n += len(whole)/200 + 1 {
		faces(bytes.NewReader(whole[:n]))
		bad := bytes.Clone(whole)
		copy(bad[n:], []byte{0xFF, 0xFF, 0xFF, 0xFF})
		faces(bytes.NewReader(bad))
	}
}
