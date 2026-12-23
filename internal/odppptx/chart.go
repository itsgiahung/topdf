package odppptx

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

const (
	maxChartRows  = 500  // rows of a chart's own table that are read
	maxChartCells = 5000 // cells of it, counting the repeats
	maxChartCols  = 16384
	maxChartLines = 1048576
)

// Chart makes a chart part of the object in a folder of the file, or nil when
// the object holds no chart. nodes is what is left of the caller's budget.
func Chart(f *ooxml.File, dir string, nodes *int) []byte {
	data, err := f.Part(dir + "/content.xml")
	if err != nil || data == nil {
		return nil
	}
	root, err := parse(data, nodes)
	if err != nil {
		return nil
	}
	chart := root.find("office:body", "office:chart", "chart:chart")
	if chart == nil {
		return nil
	}
	// a chart has styles of its own
	looks := &doc{sheet: map[string]*nd{}, cache: map[string]chain{}, def: map[string]*nd{},
		fonts: map[string]*nd{}}
	looks.index(root.find("office:automatic-styles"))
	// the numbers of the chart sit in a local table inside the chart itself
	return looks.chartPart(chart, chart.find("table:table"))
}

// chartRows gives the cells of the local table that a chart keeps its numbers
// in, one slice for each row.
func chartRows(table *nd) [][]*nd {
	if table == nil {
		return nil
	}
	var rows [][]*nd
	row, count := 0, 0
	var walk func(n *nd)
	walk = func(n *nd) {
		for _, k := range n.kids {
			switch k.name {
			case "table-row":
				row++
				var cells []*nd
				for _, cn := range k.all("table-cell") {
					for i := int(clampN(cn.Int("table:number-columns-repeated", 1), 1, maxChartCols)); i > 0 && count < maxChartCells; i-- {
						cells = append(cells, cn)
						count++
					}
				}
				if row <= maxChartRows {
					rows = append(rows, cells)
				}
			case "table-row-group", "table-rows", "table-header-rows", "table-header-row-group":
				walk(k)
			}
		}
	}
	walk(table)
	return rows
}

// seriesPlace finds the cell of the local table that names the range of a
// series: the first cell of the series carries the name as its description.
func seriesPlace(rows [][]*nd, addr string) (int, int, bool) {
	if addr == "" {
		return 0, 0, false
	}
	for r, row := range rows {
		for c, cell := range row {
			if cell != nil && words(within(cell, "desc")) == addr {
				if r == 0 {
					return 0, 0, false
				}
				return r, c, true
			}
		}
	}
	return 0, 0, false
}

// within gives the first element of that name under n, or nil.
func within(n *nd, name string) *nd {
	if n == nil {
		return nil
	}
	todo := append([]*nd(nil), n.kids...)
	for i, seen := 0, 0; i < len(todo) && seen < 200; i, seen = i+1, seen+1 {
		if todo[i].name == name {
			return todo[i]
		}
		todo = append(todo, todo[i].kids...)
	}
	return nil
}

// columnNumbers reads the numbers of one column of the local table, from a row on. A
// cell without one gives "".
func columnNumbers(rows [][]*nd, from, c int) []string {
	var out []string
	last := 0
	for r := from; r < len(rows); r++ {
		text := ""
		if c >= 0 && c < len(rows[r]) {
			text = numberText(rows[r][c])
		}
		if !plainNumber(text) {
			text = ""
		}
		if out = append(out, text); text != "" {
			last = len(out)
		}
	}
	return out[:last]
}

// plainNumber tells whether a text is a plain finite number.
func plainNumber(s string) bool {
	f, err := strconv.ParseFloat(s, 64)
	return err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
}

// column reads the texts of one column of the local table, from a row on.
func column(rows [][]*nd, from, c int) []string {
	var out []string
	for r := from; r < len(rows); r++ {
		if c < 0 || c >= len(rows[r]) {
			break
		}
		out = append(out, cellText(rows[r][c]))
	}
	return out
}

// cellText gives the text of a cell of the local table, such as a date written
// out, and only the number when there is no text.
func cellText(c *nd) string {
	if c == nil {
		return ""
	}
	if text := parText(c); text != "" {
		return text
	}
	if d := c.a("office:date-value"); d != "" { // a date the file gives no text for
		return strings.ReplaceAll(d, "T", " ")
	}
	if t := c.a("office:time-value"); t != "" {
		return t
	}
	return numberText(c)
}

// parText gives the text of the paragraphs of a cell, without the description
// that marks where its numbers go.
func parText(c *nd) string {
	var parts []string
	for _, p := range c.all("p") {
		if text := words(p); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, " ")
}

// numberText gives the number of a cell of the local table.
func numberText(c *nd) string {
	if c == nil {
		return ""
	}
	if f, ok := float(c.a("office:value")); ok {
		return trimZero(f)
	}
	return words(c)
}

// chartPart writes a c:chartSpace part.
func (d *doc) chartPart(chart, table *nd) []byte {
	if chart == nil {
		return nil
	}
	plot := chart.find("chart:plot-area")
	kind := chartKind(chart.a("chart:class"), "bar")
	// Bars or areas may have lines over them. A lying bar chart cannot.
	if kind == "line" {
		for _, sr := range plot.all("series") {
			if k := chartKind(sr.a("chart:class"), kind); k == "bar" || k == "area" {
				kind = k
				break
			}
		}
	}
	look := d.chain(plot.a("chart:style-name"))
	overlay := kind == "area" || kind == "line" || kind == "bar" && look.get("chart-properties", "chart:vertical") != "true"
	rows := chartRows(table)
	var series, lines, apart strings.Builder // apart: lines on the second axis
	var cur strings.Builder
	points := func(kind string, values []string) {
		format := ""
		if kind == "num" {
			format = `<c:formatCode>General</c:formatCode>`
		}
		fmt.Fprintf(&cur, `<c:%sRef><c:%sCache>%s<c:ptCount val="%d"/>`, kind, kind, format, len(values))
		for i, v := range values {
			if v != "" {
				fmt.Fprintf(&cur, `<c:pt idx="%d"><c:v>%s</c:v></c:pt>`, i, esc(v))
			}
		}
		fmt.Fprintf(&cur, `</c:%sCache></c:%sRef>`, kind, kind)
	}
	var along []string // where the points of a scatter chart lie; the first series gives them for the others
	n := 0
	for _, sr := range plot.all("series") {
		if n >= 20 {
			break
		}
		addr := sr.a("chart:values-cell-range-address")
		name, labels, vals := "", []string(nil), []string(nil)
		if r, c, ok := seriesPlace(rows, addr); ok {
			name = cellText(rows[0][c])
			labels = column(rows, r, 0)
			vals = columnNumbers(rows, r, c)
		}
		if len(vals) == 0 { // no hint in the table: go by the range itself
			vals = cellsOf(table, addr)
		}
		if len(vals) == 0 {
			continue
		}
		if name == "" {
			name = strings.Join(cellsOf(table, sr.a("chart:label-cell-address")), " ")
		}
		if name == "" {
			name = "Series " + strconv.Itoa(n+1)
		}
		fmt.Fprintf(&cur, `<c:ser><c:idx val="%d"/><c:order val="%d"/>`, n, n)
		fmt.Fprintf(&cur, `<c:tx><c:strRef><c:strCache><c:ptCount val="1"/><c:pt idx="0"><c:v>%s</c:v></c:pt></c:strCache></c:strRef></c:tx>`,
			esc(name))
		if c := d.seriesColour(sr); c != "" {
			fmt.Fprintf(&cur, `<c:spPr><a:solidFill><a:srgbClr val="%s"/></a:solidFill></c:spPr>`, c)
		}
		if len(labels) == 0 {
			for _, axis := range plot.all("axis") {
				if c := axis.find("chart:categories"); c != nil {
					labels = cellsOf(table, c.a("table:cell-range-address"))
					break
				}
			}
		}
		yAxis := "val"
		if kind == "scatter" {
			yAxis = "yVal"
			if r, c, ok := seriesPlace(rows, sr.find("chart:domain").a("table:cell-range-address")); ok {
				along = columnNumbers(rows, r, c)
			}
			if along == nil {
				for i := range vals {
					along = append(along, strconv.Itoa(i+1))
				}
			}
			cur.WriteString(`<c:xVal>`)
			points("num", along)
			cur.WriteString(`</c:xVal>`)
		} else {
			cur.WriteString(`<c:cat>`)
			points("str", labels)
			cur.WriteString(`</c:cat>`)
		}
		cur.WriteString(`<c:` + yAxis + `>`)
		points("num", vals)
		cur.WriteString(`</c:` + yAxis + `>`)
		to := &series
		if overlay && chartKind(sr.a("chart:class"), chartKind(chart.a("chart:class"), "bar")) == "line" {
			if to = &lines; sr.a("chart:attached-axis") == "secondary-y" {
				to = &apart
			}
		}
		if to != &series || kind == "line" || kind == "scatter" {
			cur.WriteString(`<c:smooth val="0"/>`)
		}
		cur.WriteString(`</c:ser>`)
		to.WriteString(cur.String())
		cur.Reset()
		n++
	}
	if n == 0 {
		return nil
	}
	var out strings.Builder
	out.WriteString(xmlHead + `<c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart"` +
		` xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"` +
		` xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><c:chart>`)
	if t := chart.find("chart:title"); t != nil {
		if text := words(t); text != "" {
			fmt.Fprintf(&out, `<c:title><c:tx><c:rich><a:bodyPr/><a:p><a:r><a:t>%s</a:t></a:r></a:p></c:rich></c:tx></c:title>`, esc(text))
		}
	}
	out.WriteString(`<c:plotArea><c:layout/>`)
	dir, grouping, overlap := "col", "", ""
	if look.get("chart-properties", "chart:vertical") == "true" {
		dir = "bar"
	}
	if look.get("chart-properties", "chart:percentage") == "true" {
		grouping = "percentStacked"
	} else if look.get("chart-properties", "chart:stacked") == "true" {
		grouping = "stacked"
	}
	if grouping != "" {
		overlap = `<c:overlap val="100"/>`
	} else if grouping = "standard"; kind == "bar" {
		grouping = "clustered"
	}
	const ids = `<c:axId val="1"/><c:axId val="2"/>`
	if series.Len() > 0 {
		switch kind {
		case "line":
			out.WriteString(`<c:lineChart><c:grouping val="` + grouping + `"/>` + series.String() + ids + `</c:lineChart>`)
		case "area":
			out.WriteString(`<c:areaChart><c:grouping val="` + grouping + `"/>` + series.String() + ids + `</c:areaChart>`)
		case "pie":
			out.WriteString(`<c:pieChart><c:varyColors val="1"/>` + series.String() + `</c:pieChart>`)
		case "doughnut":
			out.WriteString(`<c:doughnutChart><c:varyColors val="1"/>` + series.String() + `<c:holeSize val="50"/></c:doughnutChart>`)
		case "scatter":
			out.WriteString(`<c:scatterChart><c:scatterStyle val="lineMarker"/>` + series.String() + ids + `</c:scatterChart>`)
		default:
			out.WriteString(`<c:barChart><c:barDir val="` + dir + `"/><c:grouping val="` + grouping + `"/>` + series.String() + overlap + ids + `</c:barChart>`)
		}
	}
	if lines.Len() > 0 {
		out.WriteString(`<c:lineChart><c:grouping val="standard"/>` + lines.String() + ids + `</c:lineChart>`)
	}
	if apart.Len() > 0 {
		out.WriteString(`<c:lineChart><c:grouping val="standard"/>` + apart.String() + `<c:axId val="3"/><c:axId val="4"/></c:lineChart>`)
	}
	if kind != "pie" && kind != "doughnut" {
		for i, name := range [2]string{"catAx", "valAx"} {
			if kind == "scatter" {
				name = "valAx"
			}
			place := [2]string{"b", "l"}[i]
			if dir == "bar" {
				place = [2]string{"l", "b"}[i]
			}
			grid := ""
			for _, axis := range plot.all("axis") {
				if g := axis.find("chart:grid"); g != nil && g.a("chart:class") != "minor" && axis.a("chart:dimension") == [2]string{"x", "y"}[i] {
					grid = `<c:majorGridlines/>`
				}
			}
			fmt.Fprintf(&out, `<c:%s><c:axId val="%d"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="0"/><c:axPos val="%s"/>%s<c:crossAx val="%d"/></c:%s>`,
				name, i+1, place, grid, 2-i, name)
		}
	}
	if apart.Len() > 0 {
		out.WriteString(`<c:catAx><c:axId val="3"/><c:delete val="1"/><c:axPos val="b"/><c:crossAx val="4"/></c:catAx>` +
			`<c:valAx><c:axId val="4"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="0"/><c:axPos val="r"/><c:crosses val="max"/><c:crossAx val="3"/></c:valAx>`)
	}
	out.WriteString(`</c:plotArea>`)
	if l := chart.find("chart:legend"); l != nil {
		pos := "r"
		switch l.a("chart:legend-position") {
		case "start":
			pos = "l"
		case "top":
			pos = "t"
		case "bottom":
			pos = "b"
		}
		fmt.Fprintf(&out, `<c:legend><c:legendPos val="%s"/></c:legend>`, pos)
	}
	out.WriteString(`</c:chart>`)
	line := `<a:noFill/>`
	if g := d.chain(chart.a("chart:style-name")); g.get("graphic-properties", "draw:stroke") == "solid" {
		line = `<a:solidFill><a:srgbClr val="` + colourOr(g.get("graphic-properties", "svg:stroke-color"), "000000") + `"/></a:solidFill>`
	}
	out.WriteString(`<c:spPr><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill><a:ln w="9525">` + line + `</a:ln></c:spPr>`)
	out.WriteString(`</c:chartSpace>`)
	return []byte(out.String())
}

func or(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

// seriesColour gives the fill colour of one series, from the style it names.
func (d *doc) seriesColour(sr *nd) string {
	rgb, _ := colour(d.chain(sr.a("chart:style-name")).get("graphic-properties", "draw:fill-color"))
	return rgb
}

// chartKind names the kind of a chart:class, or gives def when there is none.
func chartKind(class, def string) string {
	switch strings.TrimPrefix(class, "chart:") {
	case "":
		return def
	case "line":
		return "line"
	case "area":
		return "area"
	case "circle":
		return "pie"
	case "ring":
		return "doughnut"
	case "scatter", "bubble":
		return "scatter"
	}
	return "bar"
}

// words gives the text of an element on one line.
func words(n *nd) string {
	if n == nil {
		return ""
	}
	return strings.TrimSpace(plain(n.raw()))
}

// float reads a number that is not NaN.
func float(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v, err == nil && v == v
}

func trimZero(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// cellsOf reads the values of a cell range of the table that a chart keeps its
// numbers in.
func cellsOf(table *nd, ref string) []string {
	if table == nil || ref == "" {
		return nil
	}
	head, tail := SplitRange(ref)
	r0, c0, ok1 := CellRef(AfterDot(head))
	r1, c1, ok2 := CellRef(AfterDot(tail))
	if !ok1 || !ok2 {
		return nil
	}
	var out []string
	row := 0
	var walk func(n *nd)
	walk = func(n *nd) {
		for _, k := range n.kids {
			switch k.name {
			case "table-row":
				row += int(clampN(k.Int("table:number-rows-repeated", 1), 1, maxChartLines))
				col := 0
				for _, cn := range k.all("table-cell") {
					col += int(clampN(cn.Int("table:number-columns-repeated", 1), 1, maxChartCols))
					if row < r0 || col < c0 || row > r1 || col > c1 {
						continue
					}
					text := words(cn)
					if f, ok := float(cn.a("office:value")); ok {
						text = trimZero(f)
					}
					if text != "" {
						out = append(out, text)
					}
					if len(out) >= 2000 {
						return
					}
				}
			case "table-row-group", "table-rows", "table-header-rows":
				walk(k)
			}
		}
	}
	walk(table)
	return out
}

// SplitRange cuts a range at the colon that stands between its two cells; a
// table name may hold a colon of its own.
func SplitRange(s string) (string, string) {
	for i := 0; i < len(s); i++ {
		if s[i] != ':' {
			continue
		}
		if _, _, ok := CellRef(AfterDot(s[:i])); !ok {
			continue
		}
		if _, _, ok := CellRef(AfterDot(s[i+1:])); ok {
			return s[:i], s[i+1:]
		}
	}
	return s, s
}

// AfterDot drops the table name in front of a cell reference.
func AfterDot(s string) string {
	if i := strings.LastIndexByte(s, '.'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// CellRef reads a reference such as $A$1 and gives its row and column.
func CellRef(s string) (row, col int, ok bool) {
	s = strings.ReplaceAll(s, "$", "")
	i := 0
	for i < len(s) && (s[i] >= 'A' && s[i] <= 'Z' || s[i] >= 'a' && s[i] <= 'z') {
		i++
	}
	if i == 0 || i == len(s) {
		return 0, 0, false
	}
	c := 0
	for _, r := range strings.ToUpper(s[:i]) {
		c = c*26 + int(r-'A') + 1
	}
	r, err := strconv.Atoi(s[i:])
	if err != nil || c < 1 || c > maxChartCols || r < 1 || r > maxChartLines {
		return 0, 0, false
	}
	return r, c, true
}
