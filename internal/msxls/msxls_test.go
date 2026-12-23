package msxls

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/itsgiahung/topdf/internal/cfb"
)

var le = binary.LittleEndian

// findStreams unpacks the compound file into its streams.
func findStreams(data []byte) (map[string][]byte, error) {
	return cfb.Streams(data)
}

// recordOf builds one BIFF record: 2 bytes of kind, 2 of length, then the body.
func recordOf(kind int, body []byte) []byte {
	d := make([]byte, 4+len(body))
	le.PutUint16(d[0:], uint16(kind))
	le.PutUint16(d[2:], uint16(len(body)))
	copy(d[4:], body)
	return d
}

// buildStream joins records into one BIFF stream.
func buildStream(records ...[]byte) []byte {
	var out []byte
	for _, r := range records {
		out = append(out, r...)
	}
	return out
}

// bofRecord builds a BOF record: version word and substream type.
func bofRecord(version uint16) []byte {
	body := make([]byte, 16)
	le.PutUint16(body[0:], version)
	// The substream type at offset 2: 0x0005 for workbook globals, 0x0010 for
	// a worksheet. The caller patches it when building a sheet.
	le.PutUint16(body[2:], 0x0005)
	return recordOf(recBof, body)
}

// sheetBof builds the BOF record of a worksheet substream.
func sheetBof() []byte {
	r := bofRecord(0x0600)
	le.PutUint16(r[4+2:], 0x0010) // body starts at offset 4 of the record
	return r
}

// eofRecord builds an EOF record.
func eofRecord() []byte {
	return recordOf(recEOF, nil)
}

// boundSheetRecord builds a BOUNDSHEET record: offset, visibility, kind, name.
// BIFF8 layout: 4 bytes offset, 1 visibility, 1 kind, 1 name length, 1 flags,
// then the name bytes.
func boundSheetRecord(at uint32, kind byte, name string) []byte {
	body := make([]byte, 8+len(name))
	le.PutUint32(body[0:], at)
	body[4] = 0 // visible
	body[5] = kind
	body[6] = byte(len(name))
	body[7] = 0 // not Unicode
	copy(body[8:], name)
	return recordOf(recBoundSheet, body)
}

// colInfoRecord builds a COLINFO record for columns first to last.
func colInfoRecord(first, last uint16) []byte {
	body := make([]byte, 12)
	le.PutUint16(body[0:], first)
	le.PutUint16(body[2:], last)
	le.PutUint16(body[4:], 2048) // width
	return recordOf(recColInfo, body)
}

// numberRecord builds a NUMBER record: row, column, xf, value.
func numberRecord(row, col, xf uint16, value float64) []byte {
	body := make([]byte, 14)
	le.PutUint16(body[0:], row)
	le.PutUint16(body[2:], col)
	le.PutUint16(body[4:], xf)
	le.PutUint64(body[6:], math.Float64bits(value))
	return recordOf(recNumber, body)
}

// labelRecord builds a LABEL record (BIFF8): row, column, xf, text.
// Body: 2 row, 2 col, 2 xf, 2 text length, 1 flags, then the text.
func labelRecord(row, col, xf uint16, text string) []byte {
	body := make([]byte, 9+len(text))
	le.PutUint16(body[0:], row)
	le.PutUint16(body[2:], col)
	le.PutUint16(body[4:], xf)
	le.PutUint16(body[6:], uint16(len(text)))
	body[8] = 0 // not Unicode
	copy(body[9:], text)
	return recordOf(recLabel, body)
}

// fixture reads one of the test files.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// unzip opens the .xlsx and gives its parts by name.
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

	// Every part has a content type: by extension from <Default> or by name
	// from <Override>.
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
		// The part the .rels belongs to: "xl/_rels/workbook.xml.rels" is the
		// relationships of "xl/workbook.xml".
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
	"SimpleChart.xls",
	"SimpleScatterChart.xls",
	"SimpleWithImages.xls",
	"WithChart.xls",
	"WithThreeCharts.xls",
}

// TestFixturesConvert checks that every fixture converts and the result is a
// well-formed package.
func TestFixturesConvert(t *testing.T) {
	for _, name := range fixtures {
		t.Run(name, func(t *testing.T) {
			xlsx, err := ToXlsx(fixture(t, name))
			if err != nil {
				t.Fatal(err)
			}
			parts := unzip(t, xlsx)
			checkPackage(t, parts)
		})
	}
}

// TestSimpleChartContent checks the values that SimpleChart.xls holds: dates
// in column A, numbers in column B, and a bar chart over them.
func TestSimpleChartContent(t *testing.T) {
	xlsx, err := ToXlsx(fixture(t, "SimpleChart.xls"))
	if err != nil {
		t.Fatal(err)
	}
	parts := unzip(t, xlsx)

	// The workbook names three sheets.
	wb := string(parts["xl/workbook.xml"])
	for _, want := range []string{`name="Sheet1"`, `name="Sheet2"`, `name="Sheet3"`} {
		if !strings.Contains(wb, want) {
			t.Errorf("workbook: %s missing", want)
		}
	}

	// Sheet1 has a date in A1 (the serial 36526.45210648148, which is
	// 1999-12-30 10:50:42) and numbers down column B.
	sheet := string(parts["xl/worksheets/sheet1.xml"])
	for _, want := range []string{
		`<c r="A1"`, `<v>36526.45210648148</v>`,
		`<c r="B1"`, `<v>3</v>`,
		`<c r="B15"`, `<v>8</v>`,
		`<col min="1"`, `width="12.44141"`,
	} {
		if !strings.Contains(sheet, want) {
			t.Errorf("sheet1: %s missing", want)
		}
	}

	// The styles hold the accounting formats and the font at index 4.
	styles := string(parts["xl/styles.xml"])
	if !strings.Contains(styles, "Dummy Font") {
		t.Errorf("styles: Dummy Font missing")
	}

	// The chart is a bar chart over Sheet1!A1:A25 and B1:B25. The date format
	// of column A appears in the chart's number cache.
	chart := string(parts["xl/charts/chart1.xml"])
	for _, want := range []string{
		"<c:barChart>",
		`<c:barDir val="col"/>`,
		"Sheet1!$A$1:$A$25",
		"Sheet1!$B$1:$B$25",
		`<c:legendPos val="r"/>`,
		`val="9999FF"`, // the series fill
		"mm-dd-yy",     // the date format of the category axis
	} {
		if !strings.Contains(chart, want) {
			t.Errorf("chart: %s missing", want)
		}
	}
}

// TestScatterChartContent checks SimpleScatterChart.xls: X and Y headers,
// two points, and a scatter chart with the series named "Y".
func TestScatterChartContent(t *testing.T) {
	xlsx, err := ToXlsx(fixture(t, "SimpleScatterChart.xls"))
	if err != nil {
		t.Fatal(err)
	}
	parts := unzip(t, xlsx)

	sheet := string(parts["xl/worksheets/sheet1.xml"])
	for _, want := range []string{
		">X</t>", ">Y</t>", // the headers
		`<v>0.5</v>`, `<v>1.5</v>`,
	} {
		if !strings.Contains(sheet, want) {
			t.Errorf("sheet1: %s missing", want)
		}
	}

	chart := string(parts["xl/charts/chart1.xml"])
	for _, want := range []string{
		"<c:scatterChart>",
		">Y</c:v>", // the series name
		"Sheet1!$A$2:$A$3",
		"Sheet1!$B$2:$B$3",
		`<c:symbol val="diamond"/>`,
		`val="33CCCC"`,
	} {
		if !strings.Contains(chart, want) {
			t.Errorf("chart: %s missing", want)
		}
	}
}

// TestWithImagesContent checks that SimpleWithImages.xls keeps its four
// pictures.
func TestWithImagesContent(t *testing.T) {
	xlsx, err := ToXlsx(fixture(t, "SimpleWithImages.xls"))
	if err != nil {
		t.Fatal(err)
	}
	parts := unzip(t, xlsx)
	var media []string
	for name := range parts {
		if strings.HasPrefix(name, "xl/media/") {
			media = append(media, name)
		}
	}
	if len(media) != 4 {
		t.Errorf("got %d pictures, want 4: %v", len(media), media)
	}
	kinds := map[string]bool{}
	for _, name := range media {
		kinds[path.Ext(name)] = true
	}
	for _, want := range []string{".jpeg", ".png", ".wmf", ".emf"} {
		if !kinds[want] {
			t.Errorf("no %s picture", want)
		}
	}
}

// TestWithChartContent checks WithChart.xls: six rows of two columns and a
// line chart with two named series.
func TestWithChartContent(t *testing.T) {
	xlsx, err := ToXlsx(fixture(t, "WithChart.xls"))
	if err != nil {
		t.Fatal(err)
	}
	parts := unzip(t, xlsx)

	sheet := string(parts["xl/worksheets/sheet1.xml"])
	for _, want := range []string{
		`<c r="A1"`, `<v>1</v>`,
		`<c r="B1"`, `<v>10</v>`,
		`<c r="A6"`, `<v>6</v>`,
		`<c r="B6"`, `<v>17</v>`,
	} {
		if !strings.Contains(sheet, want) {
			t.Errorf("sheet1: %s missing", want)
		}
	}

	chart := string(parts["xl/charts/chart1.xml"])
	for _, want := range []string{
		"<c:lineChart>",
		">1st Column</c:v>",
		">2nd Column</c:v>",
		"Sheet1!$A$1:$A$6",
		"Sheet1!$B$1:$B$6",
		`val="666699"`, // first series colour
		`val="993366"`, // second series colour
		`<c:symbol val="diamond"/>`,
		`<c:symbol val="square"/>`,
	} {
		if !strings.Contains(chart, want) {
			t.Errorf("chart: %s missing", want)
		}
	}
}

// TestThreeChartsContent checks WithThreeCharts.xls: a line chart, a pie chart
// with a title and coloured points, and an area chart with a title.
func TestThreeChartsContent(t *testing.T) {
	xlsx, err := ToXlsx(fixture(t, "WithThreeCharts.xls"))
	if err != nil {
		t.Fatal(err)
	}
	parts := unzip(t, xlsx)

	// Sheet1 has four columns of numbers: A, B, D, E.
	sheet := string(parts["xl/worksheets/sheet1.xml"])
	for _, want := range []string{
		`<c r="A1"`, `<v>1</v>`,
		`<c r="B1"`, `<v>10</v>`,
		`<c r="D1"`, `<v>5</v>`,
		`<c r="E1"`, `<v>25</v>`,
		`<c r="E6"`, `<v>100</v>`,
	} {
		if !strings.Contains(sheet, want) {
			t.Errorf("sheet1: %s missing", want)
		}
	}

	// Three chart parts.
	var charts []string
	for name := range parts {
		if strings.HasPrefix(name, "xl/charts/chart") {
			charts = append(charts, name)
		}
	}
	if len(charts) != 3 {
		t.Fatalf("got %d charts, want 3", len(charts))
	}

	all := ""
	for _, name := range charts {
		all += string(parts[name])
	}
	for _, want := range []string{
		"<c:lineChart>",
		"<c:pieChart>",
		"<c:areaChart>",
		"Pie Chart Title Thingy",
		"Sheet 3 Chart with Title",
		">Squares</c:v>",
		">Base Numbers</c:v>",
		"Sheet1!$E$1:$E$6",
		"Sheet1!$D$1:$D$6",
		"<c:dPt>", // the pie's coloured points
	} {
		if !strings.Contains(all, want) {
			t.Errorf("charts: %s missing", want)
		}
	}
}

// TestPassword patches a FILEPASS record into a fixture and expects ErrPassword.
func TestPassword(t *testing.T) {
	data := fixture(t, "WithChart.xls")
	streams, err := findStreams(data)
	if err != nil {
		t.Fatal(err)
	}
	wb := streams["workbook"]
	if wb == nil {
		t.Fatal("no workbook stream")
	}
	// Find where the workbook stream sits in the file by its first bytes.
	at := bytes.Index(data, wb[:min(64, len(wb))])
	if at < 0 {
		t.Fatal("workbook stream not found in the file")
	}
	// The first record is the BOF (kind 0x0809, 4-byte header). Patch the kind
	// of the record that follows it to FILEPASS (0x002F).
	second := at + 4 + int(le.Uint16(wb[2:]))
	if second+2 > len(data) {
		t.Fatal("no second record")
	}
	patched := bytes.Clone(data)
	patched[second] = 0x2F
	patched[second+1] = 0x00
	if _, err := ToXlsx(patched); !errors.Is(err, ErrPassword) {
		t.Errorf("got %v, want ErrPassword", err)
	}
}

// TestBrokenFiles cuts the fixture at many lengths and corrupts random bytes;
// none may panic or take over 5 seconds.
func TestBrokenFiles(t *testing.T) {
	good := fixture(t, "WithChart.xls")

	// Cut at 60 lengths.
	for i := 0; i < 60; i++ {
		n := i * len(good) / 60
		_, _ = ToXlsx(good[:n])
	}

	// 400 random corruptions, in the whole file and inside the workbook stream.
	random := rand.New(rand.NewPCG(5, 2))
	streams, err := findStreams(good)
	if err != nil {
		t.Fatal(err)
	}
	wb := streams["workbook"]
	wbAt := bytes.Index(good, wb[:64])

	for range 400 {
		bad := bytes.Clone(good)
		for range 1 + random.IntN(20) {
			if random.IntN(2) == 0 || wbAt < 0 {
				bad[random.IntN(len(bad))] = byte(random.Uint32())
			} else {
				// Inside the workbook stream.
				bad[wbAt+random.IntN(len(wb))] = byte(random.Uint32())
			}
		}
		start := time.Now()
		_, _ = ToXlsx(bad)
		if took := time.Since(start); took > 5*time.Second {
			t.Fatalf("took %v", took)
		}
	}
}

// TestHugeCounts checks that counts read from the file do not cost much time
// or memory for few bytes. Each stream is a bare BIFF stream (no CFB container).
func TestHugeCounts(t *testing.T) {
	// workbook builds a bare BIFF stream: workbook globals with one sheet,
	// then the sheet's own records.
	workbook := func(sheetRecords ...[]byte) []byte {
		sheet := buildStream(append([][]byte{sheetBof()}, append(sheetRecords, eofRecord())...)...)
		// First pass: build globals with a placeholder offset to learn its size.
		globals := buildStream(
			bofRecord(0x0600),
			boundSheetRecord(0, 0, "S"),
			eofRecord(),
		)
		// Second pass: the sheet starts right after the globals.
		globals = buildStream(
			bofRecord(0x0600),
			boundSheetRecord(uint32(len(globals)), 0, "S"),
			eofRecord(),
		)
		return append(globals, sheet...)
	}

	// A COLINFO record that names all 65536 columns.
	stream := workbook(colInfoRecord(0, 65535))
	start := time.Now()
	_, _ = ToXlsx(stream)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("colinfo took %v", took)
	}

	// An SST that claims millions of strings.
	sst := make([]byte, 8)
	le.PutUint32(sst[0:], 1000)  // total references
	le.PutUint32(sst[4:], 1<<24) // unique strings: 16 million
	stream = workbook(recordOf(recSST, sst))
	start = time.Now()
	_, _ = ToXlsx(stream)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("sst took %v", took)
	}

	// A merge record that claims 65535 merged cells but has no room for them.
	merge := make([]byte, 2)
	le.PutUint16(merge[0:], 65535)
	stream = workbook(recordOf(recMergeCells, merge))
	start = time.Now()
	_, _ = ToXlsx(stream)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("merge took %v", took)
	}

	// A MULRK record that claims many cells.
	mulrk := make([]byte, 6)
	le.PutUint16(mulrk[0:], 0)     // row
	le.PutUint16(mulrk[2:], 0)     // first column
	le.PutUint16(mulrk[4:], 65535) // last column
	stream = workbook(recordOf(recMulRK, mulrk))
	start = time.Now()
	_, _ = ToXlsx(stream)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("mulrk took %v", took)
	}
}

// TestRawStream checks that a bare BIFF stream (without the CFB container)
// also converts.
func TestRawStream(t *testing.T) {
	sheet := buildStream(
		sheetBof(),
		numberRecord(0, 0, 0, 42.5),
		labelRecord(0, 1, 0, "hello"),
		eofRecord(),
	)
	// First pass to learn the size of the globals.
	globals := buildStream(
		bofRecord(0x0600),
		boundSheetRecord(0, 0, "Sheet1"),
		eofRecord(),
	)
	globals = buildStream(
		bofRecord(0x0600),
		boundSheetRecord(uint32(len(globals)), 0, "Sheet1"),
		eofRecord(),
	)
	stream := append(globals, sheet...)
	xlsx, err := ToXlsx(stream)
	if err != nil {
		t.Fatal(err)
	}
	parts := unzip(t, xlsx)
	sheetXML := string(parts["xl/worksheets/sheet1.xml"])
	if !strings.Contains(sheetXML, "<v>42.5</v>") {
		t.Errorf("number missing: %s", sheetXML)
	}
	if !strings.Contains(sheetXML, ">hello</t>") {
		t.Errorf("text missing: %s", sheetXML)
	}
}

// TestMergedCells builds a sheet with a merged cell range and checks it
// appears in the output.
func TestMergedCells(t *testing.T) {
	// A MERGE record: count, then for each merge 2 row1, 2 row2, 2 col1, 2 col2.
	merge := make([]byte, 2+8)
	le.PutUint16(merge[0:], 1) // one merge
	le.PutUint16(merge[2:], 0) // first row
	le.PutUint16(merge[4:], 1) // last row
	le.PutUint16(merge[6:], 0) // first column
	le.PutUint16(merge[8:], 2) // last column

	sheet := buildStream(
		sheetBof(),
		recordOf(recMergeCells, merge),
		eofRecord(),
	)
	globals := buildStream(
		bofRecord(0x0600),
		boundSheetRecord(0, 0, "S"),
		eofRecord(),
	)
	globals = buildStream(
		bofRecord(0x0600),
		boundSheetRecord(uint32(len(globals)), 0, "S"),
		eofRecord(),
	)
	xlsx, err := ToXlsx(append(globals, sheet...))
	if err != nil {
		t.Fatal(err)
	}
	parts := unzip(t, xlsx)
	sheetXML := string(parts["xl/worksheets/sheet1.xml"])
	if !strings.Contains(sheetXML, `<mergeCell ref="A1:C2"/>`) {
		t.Errorf("merge missing: %s", sheetXML)
	}
}
