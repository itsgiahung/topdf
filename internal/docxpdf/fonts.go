package docxpdf

import (
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/h0rn3t/docx2pdf/document/fonts"
	"golang.org/x/image/font/sfnt"
)

// face names a font the way documents do, in small letters.
type face struct {
	family       string
	bold, italic bool
}

func folders() []string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		return []string{filepath.Join(os.Getenv("WINDIR"), "Fonts"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "Windows", "Fonts")}
	case "android":
		return []string{"/system/fonts"}
	case "darwin":
		return []string{"/System/Library/Fonts", "/Library/Fonts", filepath.Join(home, "Library", "Fonts")}
	}
	return []string{"/usr/share/fonts", "/usr/local/share/fonts", filepath.Join(home, ".local", "share", "fonts"), filepath.Join(home, ".fonts")}
}

// index finds the installed fonts, once. It reads only the names in each file.
// shortcut: fonts installed later are seen after a restart; watch the folders if
// anybody minds.
var index = sync.OnceValue(func() map[face]string {
	found := map[face]string{}
	for _, folder := range folders() {
		if !filepath.IsAbs(folder) {
			continue
		}
		_ = filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
			switch strings.ToLower(filepath.Ext(path)) {
			case ".ttf", ".otf", ".ttc", ".otc":
			default:
				return nil
			}
			file, err := os.Open(path)
			if err != nil {
				return nil
			}
			defer file.Close()
			all, err := sfnt.ParseCollectionReaderAt(file)
			if err != nil {
				return nil
			}
			for i := range all.NumFonts() {
				font, err := all.Font(i)
				if err != nil {
					continue
				}
				key := faceOf(font)
				if _, ok := found[key]; !ok {
					found[key] = path
				}
			}
			return nil
		})
	}
	return found
})

// faceOf reads the name of a font. The style comes in the first of many
// languages, Catalan for those of Windows, so the PostScript name helps.
func faceOf(font *sfnt.Font) face {
	name := func(id sfnt.NameID) string {
		s, _ := font.Name(nil, id)
		return strings.ToLower(s)
	}
	style, script := name(sfnt.NameIDSubfamily), name(sfnt.NameIDPostScript)
	slanted := func(s string) bool { return strings.Contains(s, "italic") || strings.Contains(s, "oblique") }
	return face{name(sfnt.NameIDFamily), strings.Contains(style, "bold") || strings.Contains(script, "-bold"), slanted(style) || slanted(script)}
}

// maxFonts bounds what is loaded for one document. A font for Chinese has 20 MB.
const maxFonts = 96 << 20

// installed gives the fonts of this computer that help with a document: those it
// names, and stand-ins for characters the built-in ones lack.
func installed(docx []byte) (out [][]byte) {
	names, left, rare, math, vietnamese := asks(docx)
	total := 0
	seen := map[string]bool{}
	read := func(f face) []byte {
		path := index()[f]
		if path == "" || seen[path] {
			return nil
		}
		seen[path] = true
		data, err := os.ReadFile(path)
		if err != nil || total+len(data) > maxFonts {
			return nil
		}
		total += len(data)
		switch {
		case f.family == "carlito":
			data = mend(data)
		case strings.HasPrefix(f.family, "noto s") && strings.Contains(f.family, "cjk"):
			setLines(data, [3]int{1760, -288, 0}) // as SimSun and MS Mincho, which they stand for
		case strings.HasPrefix(f.family, "noto sans symbols"), f.family == "dejavu sans":
			// Documents of Google name them; Office has neither and draws Calibri.
			setLines(data, [3]int{1536, -512, 452})
		}
		return data
	}
	// Without the old Vietnamese fonts their text is drawn in these.
	if slices.ContainsFunc(names, func(name string) bool {
		return strings.HasPrefix(name, ".vn") || strings.HasPrefix(name, "vni-")
	}) {
		names = append(names, "times new roman", "arial")
	}
	// A missing font with serifs is drawn in Cambria, and that in its double.
	names = append(names, "cambria")
	caladea := !vietnamese && index()[face{family: "caladea"}] != "" // it lacks ạ, ế…
	if index()[face{family: "cambria"}] == "" && caladea {
		names = append(names, "caladea")
	}
	for _, name := range names {
		if first, _, _ := strings.Cut(name, " "); (ofSigns(name) || name == "symbol") && index()[face{family: name}] == "" {
			names = append(names, first+" signs")
		}
	}
	if math {
		names = append(names, mathFonts...)
	}
	for _, name := range names {
		for i := range 4 {
			f := face{name, i&1 != 0, i&2 != 0}
			data := read(f)
			if data == nil && index()[f] == "" && (name != "cambria" || !caladea) {
				data = double(f)
			}
			if data != nil {
				out = append(out, data)
				drop(left, data)
			}
		}
	}
	for i, name := range standIns {
		if i == symbolFonts {
			clear(rare)
		}
		n := len(left) + len(rare)
		if n == 0 {
			break
		}
		if data := read(face{family: name}); data != nil {
			drop(left, data)
			if drop(rare, data); len(left)+len(rare) < n {
				out = append(out, data)
			}
		}
	}
	return out
}

// standIns are the fonts docxide-pdf turns to for letters and signs that the
// document's own font lacks, such as the ticked box.
var standIns = []string{"segoe ui symbol", "noto sans symbols 2", "dejavu sans", "noto sans symbols", "noto sans math", "noto sans cjk sc", "noto sans cjk jp", "microsoft yahei", "simsun", "ms gothic", "malgun gothic", "noto serif cjk sc"}

// symbolFonts is how many of them, all small, are asked for the signs of a
// missing Wingdings; the ones after are for Chinese.
const symbolFonts = 4

// signs are what docxide-pdf turns the codes of such a font into.
const signs = "□▪▫■●○◉◊★☎☑☒☹☺✂✆✉✍✌☜☝☞☟☠✈☼❄✏✓✔✗✞✡☯✦✪✰✴✵✶✹❀✿❍❑❒❖❝❞➢➲⌘⌛⌨⌫⌦①②③④⑤⑥⑦⑧⑨⑩⓪⓿❶❷❸❹❺❻❼❽❾❿" +
	"←↑→↓↔↖↗↘↙↵⇐⇑⇒⇓⇔⇦⇧⇨⇩▭▲△▶▷▼▽◀◁◆◇◎∀∂∃∅∇∈∉∋∏∑−∗√∝∞∠∧∨∩∪∫∴≅≈≠≡≤≥⊂⊃⊄⊆⊇⊕⊗⊥⋅⌠⌡ℑ℘ℜℵ′″♠♣♥♦"

// formulaSigns are those of MathType's formulas, which are pictures.
const formulaSigns = "∈∉∅∪∩⊂⊃⇒⇔⊥∥∠∀∃∧∨∇⋅⋯ℝℤℕℚℂ"

// mathFonts can build fractions and roots; docxide-pdf takes the first it gets.
var mathFonts = []string{"cambria math", "stix two math", "noto sans math", "latin modern math"}

func drop(left map[rune]bool, font []byte) {
	all, err := sfnt.ParseCollection(font)
	if err != nil {
		return
	}
	first, err := all.Font(0)
	if err != nil {
		return
	}
	var b sfnt.Buffer
	for r := range left {
		if n, err := first.GlyphIndex(&b, r); err == nil && n != 0 {
			delete(left, r)
		}
	}
}

// fontNames calls add with what the attributes that name a font say. A regular
// expression takes longer over a big table than laying it out.
func fontNames(text []byte, add func(string), attributes ...string) {
	for _, attribute := range attributes {
		for rest := text; ; {
			i := bytes.Index(rest, []byte(attribute))
			if i < 0 {
				break
			}
			rest = rest[i+len(attribute):]
			if n := bytes.IndexByte(rest[:min(len(rest), 257)], '"'); n > 0 {
				add(strings.ToLower(string(rest[:n])))
			}
		}
	}
}

// ofSigns tells the fonts whose letters are pictures.
func ofSigns(name string) bool {
	return strings.HasPrefix(name, "wingdings") || name == "webdings"
}

// strange tells the codes such fonts use, but for the usual two bullets.
func strange(c rune) bool { return c > 0xF020 && c < 0xF100 && c != 0xF0A7 && c != 0xF0B7 }

// asks reads the names of the fonts a document uses, in small letters, and the
// characters that no built-in font has, the signs it may need, and whether it
// has formulas or Vietnamese.
func asks(docx []byte) (names []string, left, rare map[rune]bool, math, vietnamese bool) {
	left, rare = map[rune]bool{}, map[rune]bool{}
	z, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		return nil, left, rare, false, false
	}
	budget := int64(64 << 20)
	var eastern []string // LibreOffice names one, of 20 MB, in every document
	wide := false
	for _, f := range z.File {
		formula := strings.HasSuffix(f.Name, ".wmf")
		if !strings.HasPrefix(f.Name, "word/") || !formula && !strings.HasSuffix(f.Name, ".xml") || budget <= 0 {
			continue
		}
		r, err := f.Open()
		if err != nil {
			continue
		}
		text, _ := io.ReadAll(io.LimitReader(r, budget))
		r.Close()
		budget -= int64(len(text))
		if formula {
			if signsIn := bytes.Contains(text, []byte("Symbol\x00")) || bytes.Contains(text, []byte(" Extra\x00")); signsIn && !left['∈'] {
				for _, c := range formulaSigns {
					left[c] = true
				}
				for _, name := range []string{"symbol", "mt extra", "euclid symbol", "euclid extra", "euclid math one", "times new roman"} {
					if !slices.Contains(names, name) {
						names = append(names, name)
					}
				}
			}
			continue
		}
		math = math || bytes.Contains(text, []byte("<m:oMath"))
		codes := bytes.Contains(text, []byte(`w:char="F0`)) || bytes.Contains(text, []byte(`w:char="f0`))
		body := bytes.Contains(text, []byte("<w:body"))
		last := ""
		fontNames(text, func(name string) {
			if name == last { // a table repeats one name for every cell
				return
			}
			last = name
			codes = codes || body && ofSigns(name)
			if len(names) < 200 && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}, `ascii="`, `hAnsi="`, `cs="`, `typeface="`, `font="`)
		fontNames(text, func(name string) {
			// The double of this one has only Latin letters.
			if len(eastern) < 50 && name != "arial unicode ms" && !slices.Contains(eastern, name) {
				eastern = append(eastern, name)
			}
		}, `eastAsia="`)
		wide = wide || bytes.Contains(text, []byte(`hint="eastAsia"`))
		for _, c := range string(text) {
			if c > 0x7F && len(left) < 20000 {
				left[c] = true
			}
			codes = codes || strange(c)
			wide = wide || c >= 0x1100 && c < 0x1200 || c >= 0x2E80 && c < 0xE000 || c >= 0xF900 && c < 0xFB00 || c >= 0xFF00 && c < 0xFFF0 || c >= 0x20000
		}
		if codes {
			for _, c := range signs {
				rare[c] = true
			}
		}
	}
	if wide {
		names = append(names, eastern...)
	}
	for c := range left {
		vietnamese = vietnamese || c >= 0x1EA0 && c <= 0x1EF9
	}
	drop(left, fonts.Bytes(fonts.Sans, false, false))
	drop(left, fonts.Bytes(fonts.Serif, false, false))
	return names, left, rare, math, vietnamese
}
