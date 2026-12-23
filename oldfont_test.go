package topdf

import (
	"archive/zip"
	"bytes"
	"testing"
)

// Old Vietnamese fonts are looked for by name, in either kind of file.
func TestNamesOldFont(t *testing.T) {
	packed := func(name, text string) []byte {
		var out bytes.Buffer
		z := zip.NewWriter(&out)
		w, _ := z.Create(name)
		w.Write([]byte(text))
		z.Close()
		return out.Bytes()
	}
	for _, c := range []struct {
		file []byte
		want bool
	}{
		{[]byte("..VNI-Times.."), true},
		{[]byte(".\x00V\x00n\x00T\x00"), true},
		{[]byte("Times New Roman"), false},
		{packed("word/document.xml", `<w:rFonts w:ascii=".VnTime"/>`), true},
		{packed("word/document.xml", `<w:rFonts w:ascii="Arial"/>`), false},
		{packed("media/a.bin", `.VnTime`), false},
	} {
		if got := namesOldFont(c.file); got != c.want {
			t.Errorf("%q: %v", c.file[:min(len(c.file), 20)], got)
		}
	}
}
