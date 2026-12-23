package docxpdf

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// TestWriteWidths makes widths.gz again:
//
//	REAL_FONTS=folder go test -run WriteWidths ./internal/docxpdf
func TestWriteWidths(t *testing.T) {
	folder := os.Getenv("REAL_FONTS")
	if folder == "" {
		t.Skip("needs the real fonts")
	}
	found := map[string]string{}
	files, _ := filepath.Glob(filepath.Join(folder, "*"))
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if at := int(be32(data, 12)); bytes.HasPrefix(data, []byte("ttcf")) { // the first of a collection
			data = slices.Concat(data[at:at+12+16*int(be(data, at+4))], data)
			for i := range int(be(data, 4)) {
				at := 12 + 16*i + 8
				copy(data[at:], be32bytes(be32(data, at)+uint32(12+16*int(be(data, 4)))))
			}
		}
		f, err := sfnt.Parse(data)
		if err != nil {
			t.Log(path, err)
			continue
		}
		tables, units := tablesOf(data), int(f.UnitsPerEm())
		var b sfnt.Buffer
		name := faces(bytes.NewReader(data))[0]
		key := name.family + "\t"
		if name.bold {
			key += "b"
		}
		if name.italic {
			key += "i"
		}
		var numbers []string
		for i, place := range lineTables {
			v := int(int16(be(tables[place.table], place.at)))
			if i == len(lineTables)-1 {
				v &= useTypo
			} else if i > 5 {
				v = int(uint16(v))
			}
			if i < len(lineTables)-1 {
				v = v * 2048 / units
			}
			numbers = append(numbers, fmt.Sprint(v))
		}
		for _, r := range alphabet() {
			g, err := f.GlyphIndex(&b, r)
			width := fixed.Int26_6(0)
			if err == nil && g != 0 {
				width, err = f.GlyphAdvance(&b, g, fixed.I(2048), font.HintingNone)
				if err != nil {
					t.Fatal(err)
				}
			}
			numbers = append(numbers, fmt.Sprint(width.Round()))
		}
		if name.family == "symbol" || ofSigns(name.family) { // their letters are drawn with other fonts
			numbers = numbers[:len(lineTables)]
			done := map[rune]bool{'▪': name.family == "wingdings"} // several codes turn into it, see below
			add := func(code int, r rune) {
				g, err := f.GlyphIndex(&b, rune(0xF000+code))
				if err != nil || g == 0 || done[r] {
					return
				}
				done[r] = true
				box, width, err := f.GlyphBounds(&b, g, fixed.I(2048), font.HintingNone)
				if err != nil {
					t.Fatal(err)
				}
				numbers = append(numbers, fmt.Sprint(int(r), width.Round(), box.Min.X.Round(), -box.Max.Y.Round(), box.Max.X.Round(), -box.Min.Y.Round()))
			}
			for _, s := range signsOf(t, name.family) {
				add(s.code, s.sign)
			}
			if name.family == "wingdings" {
				delete(done, '▪')
				add(0xA7, '▪')
			}
			key = name.family + " signs\t"
		}
		found[key] = strings.Join(numbers, " ")
		if name.family == "aptos" || name.family == "aptos display" { // documents made with them ask for kerning
			found[key] += pairs(t, f)
		}
	}
	var lines []string
	for key, numbers := range found {
		lines = append(lines, key+"\t"+numbers)
	}
	slices.Sort(lines)
	var out bytes.Buffer
	z, _ := gzip.NewWriterLevel(&out, 9)
	fmt.Fprintln(z, strings.Join(lines, "\n"))
	z.Close()
	if err := os.WriteFile("widths.gz", out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d faces, %d bytes", len(lines), out.Len())
}

// pairs sorts the letters into classes that stand alike before or after the
// others, and gives both and the distances between them.
func pairs(t *testing.T, f *sfnt.Font) string {
	var b sfnt.Buffer
	all := alphabet()
	glyphs := make([]sfnt.GlyphIndex, len(all))
	for i, r := range all {
		glyphs[i], _ = f.GlyphIndex(&b, r)
	}
	table := make([][]int, len(all))
	for i := range all {
		table[i] = make([]int, len(all))
		for j := range all {
			if k, err := f.Kern(&b, glyphs[i], glyphs[j], fixed.I(2048), font.HintingNone); err == nil && glyphs[i] != 0 && glyphs[j] != 0 {
				table[i][j] = k.Round()
			}
		}
	}
	turned := func(in [][]int) [][]int {
		out := make([][]int, len(in[0]))
		for i := range out {
			for j := range in {
				out[i] = append(out[i], in[j][i])
			}
		}
		return out
	}
	classes := func(in [][]int) (string, [][]int) {
		var kinds [][]int
		var class []string
		for _, row := range in {
			at := slices.IndexFunc(kinds, func(k []int) bool { return slices.Equal(k, row) })
			if at < 0 {
				at = len(kinds)
				kinds = append(kinds, row)
			}
			class = append(class, fmt.Sprint(at))
		}
		return strings.Join(class, " "), kinds
	}
	first, rows := classes(table)
	second, columns := classes(turned(rows))
	t.Logf("%d by %d classes", len(rows), len(columns))
	return "\t" + first + "\t" + second + "\t" + strings.Trim(fmt.Sprint(slices.Concat(turned(columns)...)), "[]")
}

type code struct {
	code int
	sign rune
}

// signsOf reads what docxide-pdf turns the codes of a font into.
func signsOf(t *testing.T, family string) (out []code) {
	patch, err := os.ReadFile("wasm/docxide.patch")
	if err != nil {
		t.Fatal(err)
	}
	table := "+static " + strings.ReplaceAll(strings.ToUpper(family), " ", "_") + ":"
	_, rest, _ := strings.Cut(string(patch), table)
	rest, _, _ = strings.Cut(rest, "];")
	for _, m := range regexp.MustCompile(`\(0x(..), '(.)'\)`).FindAllStringSubmatch(rest, -1) {
		n, _ := strconv.ParseInt(m[1], 16, 32)
		out = append(out, code{int(n), []rune(m[2])[0]})
	}
	if len(out) == 0 {
		t.Fatal("no signs of", family)
	}
	return out
}

func be32bytes(v uint32) []byte { return []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)} }

func TestDoubles(t *testing.T) {
	if len(widths()) < 50 {
		t.Fatalf("widths of only %d faces", len(widths()))
	}
	for f, m := range widths() {
		data := bytes.Replace(double(f), []byte("kern"), []byte("kerx"), 1) // this package cannot read its format
		parsed, err := sfnt.Parse(data)
		if err != nil {
			t.Fatalf("%v: %v", f, err)
		}
		var b sfnt.Buffer
		if name, _ := parsed.Name(&b, sfnt.NameIDFamily); name != f.family {
			t.Errorf("%v is called %q", f, name)
		}
		for _, r := range "ẬếộỹỦ" { // the accents are still there, not flat
			g, _ := parsed.GlyphIndex(&b, r)
			bare, _ := parsed.GlyphIndex(&b, map[rune]rune{'Ậ': 'A', 'ế': 'e', 'ộ': 'o', 'ỹ': 'y', 'Ủ': 'U'}[r])
			area := func(g sfnt.GlyphIndex) (sum float64) { // of everything it draws
				lines, err := parsed.LoadGlyph(&b, g, fixed.I(2048), nil)
				if err != nil {
					t.Fatalf("%v %c: %v", f, r, err)
				}
				var last fixed.Point26_6
				for _, s := range lines {
					end := s.Args[map[sfnt.SegmentOp]int{sfnt.SegmentOpQuadTo: 1, sfnt.SegmentOpCubeTo: 2}[s.Op]]
					if s.Op != sfnt.SegmentOpMoveTo {
						sum += float64(last.X)*float64(end.Y) - float64(end.X)*float64(last.Y)
					}
					last = end
				}
				return max(sum, -sum) / 2 / 64 / 64
			}
			if with, without := area(g), area(bare); g != 0 && bare != 0 && with < without+10000 {
				t.Errorf("%v %c has an area of %.0f, without accents %.0f", f, r, with, without)
			}
		}
		if s, ok := m.signs['•']; ok { // as round as the real one
			g, _ := parsed.GlyphIndex(&b, '•')
			box, width, err := parsed.GlyphBounds(&b, g, fixed.I(2048), font.HintingNone)
			got := []int{width.Round(), box.Min.X.Round(), -box.Max.Y.Round(), box.Max.X.Round(), -box.Min.Y.Round()}
			for i, want := range append([]int{s.width}, s.box[:]...) {
				if err != nil || got[i] < want-3 || got[i] > want+3 {
					t.Errorf("the bullet of %v is %v, want %v (%v)", f, got, s, err)
					break
				}
			}
		}
		units := fixed.I(int(parsed.UnitsPerEm()))
		for i, r := range alphabet() {
			g, err := parsed.GlyphIndex(&b, r)
			if err != nil || g == 0 || m.widths[i] == 0 {
				continue
			}
			if _, err := parsed.LoadGlyph(&b, g, units, nil); err != nil {
				t.Fatalf("%v %c: %v", f, r, err)
			}
			width, _ := parsed.GlyphAdvance(&b, g, fixed.I(2048), font.HintingNone)
			if strings.ContainsRune("AaẬộĐ 0", r) && (width.Round() < m.widths[i]-1 || width.Round() > m.widths[i]+1) {
				t.Errorf("%v %c is %d wide, want %d", f, r, width.Round(), m.widths[i])
			}
		}
	}
}
