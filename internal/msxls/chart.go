package msxls

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// The chart records we read, from [MS-XLS] 2.1.11.
const (
	chartSeries     = 0x1003
	chartData       = 0x1006
	chartLineLook   = 0x1007
	chartMarker     = 0x1009
	chartAreaLook   = 0x100A
	chartLabels     = 0x100C // AttachedLabel
	chartSeriesText = 0x100D
	chartGroup      = 0x1014
	chartLegend     = 0x1015
	chartBar        = 0x1017
	chartLine       = 0x1018
	chartPie        = 0x1019
	chartArea       = 0x101A
	chartScatter    = 0x101B
	chartAxis       = 0x101D
	chartRange      = 0x101F
	chartAxisLine   = 0x1021
	chartText       = 0x1025
	chartFont       = 0x1026
	chartTitleLink  = 0x1027
	chartFrame      = 0x1032
	chartBegin      = 0x1033
	chartEnd        = 0x1034
	chartPlot       = 0x1035
	chartRadar      = 0x103E
	chartRadarFull  = 0x1040
	chartAxisParent = 0x1041
	chartToGroup    = 0x1045
	chartLink       = 0x1051
	chartPieOfPie   = 0x1061
)

// look is how a series, a point or a frame is painted: a colour, "" for the
// usual one, "none" for nothing.
type look struct {
	line, fill, marker string
	width              int // in EMU
	set                bool
}

// series is one series of a chart.
type series struct {
	title        string
	values, cats area
	group        int
	look         look
	points       map[int]look
	labels       int // what the series or some of its points writes next to them
}

// plot is one group of series drawn the same way.
type plot struct {
	kind, dir, group string
	hole             int
	second           bool // drawn against the axes at the other side
}

// axisLook is what a chart says of one axis.
type axisLook struct {
	title    string
	grid     bool
	min, max string
}

// chart is one chart of a sheet, as far as it can be read.
type chart struct {
	plots       []plot
	title       string
	titleFont   int
	legend      string // where it stands, "" for none
	series      []series
	axes        [2][2]axisLook // of the first and the second group: categories, values
	frame, area look
}

// chartList reads the charts of a sheet, in the order of the file.
func (b *book) chartList(all []record) []chart {
	var out []chart
	for i := 0; i < len(all); i++ {
		if !isBOF(all[i]) || cfb.U16(all[i].body, 2) != 0x0020 {
			continue
		}
		stream, next := chartStream(all, i)
		i = next
		out = append(out, b.readChart(stream))
	}
	return out
}

// chartStream gives the records of the chart substream that starts at i.
func chartStream(all []record, i int) ([]record, int) {
	start, depth := i, 0
	for ; i < len(all); i++ {
		if isBOF(all[i]) {
			depth++
		} else if all[i].kind == recEOF {
			if depth--; depth <= 0 {
				return all[start : i+1], i
			}
		}
	}
	return all[start:], len(all)
}

// readChart walks the blocks of a chart: what a record means depends on the one
// that opened the block around it.
func (b *book) readChart(stream []record) chart {
	c := chart{}
	var stack []int
	last := 0
	in := func(kind int) bool { return slices.Contains(stack, kind) }
	point, axis, words, font := -1, 0, "", 0
	group := 0 // of axes
	for _, r := range stream {
		d := r.body
		top := 0
		if len(stack) > 0 {
			top = stack[len(stack)-1]
		}
		var s *series
		if len(c.series) > 0 && in(chartSeries) {
			s = &c.series[len(c.series)-1]
		}
		switch r.kind {
		case chartBegin:
			if len(stack) > 64 {
				return chart{}
			}
			stack = append(stack, last)
		case chartEnd:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case chartSeries:
			c.series = append(c.series, series{points: map[int]look{}})
		case chartLink:
			if s == nil || top != chartSeries {
				break
			}
			if a, ok := b.readArea(cfb.Cut(d, 8, cfb.U16(d, 6))); ok {
				switch cfb.U8(d, 0) {
				case 1:
					s.values = a
				case 2:
					s.cats = a
				}
			}
			if name, ok := b.readArea(cfb.Cut(d, 8, cfb.U16(d, 6))); ok && cfb.U8(d, 0) == 0 && s.title == "" {
				for _, one := range b.cellsOf(name) {
					if s.title = strings.TrimSpace(s.title + " " + one.words()); len(s.title) > 1000 {
						break
					}
				}
			}
		case chartSeriesText:
			if top == chartSeries && s != nil {
				s.title = b.chartWords(d)
			} else if top == chartText {
				words = b.chartWords(d)
			}
		case chartToGroup:
			if s != nil {
				s.group = cfb.U16(d, 0)
			}
		case chartData:
			point = cfb.U16(d, 0)
		case chartLabels:
			// shortcut: labels of single points are shown for the whole series.
			if top == chartData && s != nil {
				s.labels |= cfb.U16(d, 0)
			}
		case chartLineLook, chartAreaLook, chartMarker:
			var at *look
			switch {
			case top == chartData && s != nil:
				if point != 0xFFFF {
					l := s.points[point]
					l.read(r)
					s.points[point] = l
					break
				}
				at = &s.look
			case top == chartFrame && len(stack) == 2:
				at = &c.frame
			case top == chartFrame && !in(chartText) && !in(chartLegend):
				at = &c.area
			}
			if at != nil {
				at.read(r)
			}
		case chartAxisParent:
			group = cfb.U16(d, 0) & 1
		case chartAxis:
			axis = min(cfb.U16(d, 0), 2)
		case chartAxisLine:
			if axis < 2 && cfb.U16(d, 0) == 1 {
				c.axes[group][axis].grid = true
			}
		case chartRange:
			if axis == 1 && len(d) >= 42 {
				if flags := cfb.U16(d, 40); flags&1 == 0 {
					c.axes[group][1].min = value(f64(d, 0))
				}
				if flags := cfb.U16(d, 40); flags&2 == 0 {
					c.axes[group][1].max = value(f64(d, 8))
				}
			}
		case chartLegend:
			c.legend = "r"
			if at := cfb.U8(d, 16); at < 5 {
				c.legend = [5]string{"b", "tr", "t", "r", "l"}[at]
			}
		case chartText:
			words, font = "", 0
		case chartFont:
			font = cfb.U16(d, 0)
		case chartTitleLink:
			switch cfb.U16(d, 0) {
			case 1:
				c.title, c.titleFont = words, font
			case 2:
				c.axes[group][1].title = words
			case 3:
				c.axes[group][0].title = words
			}
		case chartGroup:
			c.plots = append(c.plots, plot{second: group == 1})
		default:
			if p := readPlot(r); p.kind != "" && len(c.plots) > 0 {
				p.second = c.plots[len(c.plots)-1].second
				c.plots[len(c.plots)-1] = p
			}
		}
		last = r.kind
	}
	c.series = slices.DeleteFunc(c.series, func(s series) bool { return s.values.text(b) == "" })
	b.spend(len(stream))
	return c
}

// readPlot reads how a group of series is drawn. Charts in space are drawn flat,
// and surfaces, which cannot be, are left out.
func readPlot(r record) plot {
	flags := cfb.U16(r.body, 0)
	p := plot{group: "standard"}
	stack := func(stacked, percent int) {
		if flags&stacked != 0 {
			p.group = "stacked"
		}
		if flags&percent != 0 {
			p.group = "percentStacked"
		}
	}
	switch r.kind {
	case chartBar:
		flags = cfb.U16(r.body, 4)
		p.kind, p.dir, p.group = "bar", "col", "clustered"
		if flags&1 != 0 {
			p.dir = "bar"
		}
		stack(2, 4)
	case chartLine:
		p.kind = "line"
		stack(1, 2)
	case chartArea:
		p.kind = "area"
		stack(1, 2)
	case chartPie:
		p.kind = "pie"
		if p.hole = min(cfb.U16(r.body, 2), 90); p.hole > 0 {
			p.kind = "doughnut"
		}
	case chartPieOfPie:
		p.kind = "pie"
	case chartScatter:
		p.kind = "scatter"
	case chartRadar, chartRadarFull:
		p.kind = "radar"
	}
	return p
}

// read takes the colours of a LineFormat, AreaFormat or MarkerFormat record.
func (l *look) read(r record) {
	d := r.body
	colour := func(at int) string { return rgbOf(cfb.U32(d, at)) }
	l.set = true
	switch r.kind {
	case chartLineLook:
		l.width = [4]int{3175, 9525, 19050, 28575}[min(max(cfb.I16(d, 6)+1, 0), 3)]
		if cfb.U16(d, 4) == 5 {
			l.line = "none"
		} else if cfb.U16(d, 8)&1 == 0 {
			l.line = colour(0)
		}
	case chartAreaLook:
		if cfb.U16(d, 8) == 0 && cfb.U16(d, 10)&1 == 0 {
			l.fill = "none"
		} else if cfb.U16(d, 10)&1 == 0 {
			l.fill = colour(0)
		}
	case chartMarker:
		if cfb.U16(d, 8) == 0 && cfb.U16(d, 10)&1 == 0 {
			l.marker = "none"
		} else if cfb.U16(d, 10)&1 == 0 {
			l.marker = colour(4)
		}
	}
}

// chartWords reads the text a chart keeps inside a record.
func (b *book) chartWords(d []byte) string {
	text, _ := b.text(d, 2, 1)
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return -1
		}
		return r
	}, text)
}

// chartFrame writes one chart part and the frame that holds it in the drawing.
func (b *book) chartFrame(anchor string, c chart) string {
	inner := b.chartXML(c)
	if inner == "" {
		return ""
	}
	o := &b.out
	o.charts++
	name := "xl/charts/chart" + itoa(o.charts) + ".xml"
	o.files[name] = []byte(inner)
	o.override(name, "application/vnd.openxmlformats-officedocument.drawingml.chart+xml")
	id := o.rel("chart", "../charts/chart"+itoa(o.charts)+".xml")
	o.ids++
	return anchor + `<xdr:graphicFrame macro=""><xdr:nvGraphicFramePr><xdr:cNvPr id="` + itoa(o.ids) +
		`" name="Chart ` + itoa(o.ids) + `"/><xdr:cNvGraphicFramePr/></xdr:nvGraphicFramePr>` +
		`<xdr:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/></xdr:xfrm>` +
		`<a:graphic><a:graphicData uri="` + chartNS + `"><c:chart r:id="` + id + `"/></a:graphicData></a:graphic>` +
		`</xdr:graphicFrame><xdr:clientData/></xdr:twoCellAnchor>`
}

// paint writes a colour, or that there is none.
func paint(colour string) string {
	switch colour {
	case "":
		return ""
	case "none":
		return "<a:noFill/>"
	}
	return `<a:solidFill><a:srgbClr val="` + colour + `"/></a:solidFill>`
}

func (l look) xml() string {
	return "<c:spPr>" + paint(l.fill) + `<a:ln w="` + itoa(max(l.width, 9525)) + `">` + paint(l.line) + "</a:ln></c:spPr>"
}

// automatic is the colour Excel gives the n-th series: of its palette, from 24
// for what is filled and from 32 for lines.
func (b *book) automatic(n int, line bool) string {
	at := 24 + n%40
	if line {
		at = 32 + n%32
	}
	return fmt.Sprintf("%06X", b.palette[at])
}

// finish fills in the colours that a series leaves to Excel.
func (b *book) finish(l look, n int, kind string) look {
	if kind == "line" || kind == "scatter" || kind == "radar" {
		if l.line == "" {
			l.line = b.automatic(n, true)
		}
		if l.marker == "" {
			l.marker = b.automatic(n, true)
		}
		l.fill = ""
		return l
	}
	if l.fill == "" {
		l.fill = b.automatic(n, false)
	}
	if l.line == "" {
		l.line = "000000"
	}
	return l
}

// chartXML writes one chart, with the values the file saved for its series.
func (b *book) chartXML(c chart) string {
	var plots strings.Builder
	flat := false     // without axes
	var drawn [2]bool // the groups of axes that have something on them
	number := 0
	for i, p := range c.plots {
		var ser strings.Builder
		for n, s := range c.series {
			if s.group != i || p.kind == "" {
				continue
			}
			number++
			ser.WriteString(b.seriesXML(p, s, n))
		}
		if ser.Len() == 0 {
			continue
		}
		tag := p.kind + "Chart"
		plots.WriteString("<c:" + tag + ">")
		switch p.kind {
		case "bar":
			plots.WriteString(`<c:barDir val="` + p.dir + `"/><c:grouping val="` + p.group + `"/><c:varyColors val="0"/>`)
		case "line", "area":
			plots.WriteString(`<c:grouping val="` + p.group + `"/><c:varyColors val="0"/>`)
		case "pie", "doughnut":
			plots.WriteString(`<c:varyColors val="1"/>`)
		case "scatter":
			plots.WriteString(`<c:scatterStyle val="lineMarker"/><c:varyColors val="0"/>`)
		case "radar":
			plots.WriteString(`<c:radarStyle val="marker"/><c:varyColors val="0"/>`)
		}
		plots.WriteString(ser.String())
		switch p.kind {
		case "bar":
			plots.WriteString(`<c:gapWidth val="150"/>`)
			if p.group != "clustered" {
				plots.WriteString(`<c:overlap val="100"/>`)
			}
		case "line":
			plots.WriteString(`<c:marker val="1"/>`)
		case "pie":
			plots.WriteString(`<c:firstSliceAng val="0"/>`)
		case "doughnut":
			plots.WriteString(`<c:firstSliceAng val="0"/><c:holeSize val="` + itoa(max(p.hole, 10)) + `"/>`)
		}
		if p.kind == "pie" || p.kind == "doughnut" {
			flat = true
		} else {
			if p.second {
				drawn[1] = true
				plots.WriteString(`<c:axId val="3"/><c:axId val="4"/>`)
			} else {
				drawn[0] = true
				plots.WriteString(`<c:axId val="1"/><c:axId val="2"/>`)
			}
		}
		plots.WriteString("</c:" + tag + ">")
	}
	if number == 0 {
		return ""
	}
	body := plots.String()
	if drawn[1] && !drawn[0] { // nothing on the first axes: the second are the only ones
		body = strings.ReplaceAll(body, `<c:axId val="3"/><c:axId val="4"/>`, `<c:axId val="1"/><c:axId val="2"/>`)
		c.axes[0] = c.axes[1]
	}
	var w strings.Builder
	w.WriteString(header + `<c:chartSpace xmlns:c="` + chartNS + `" xmlns:a="` + drawNS + `" xmlns:r="` + docRelNS + `"><c:roundedCorners val="0"/><c:chart>`)
	if c.title != "" {
		f := font{height: 240, weight: 700}
		if c.titleFont > 0 && c.titleFont < len(b.fonts) {
			f = b.fonts[c.titleFont]
		}
		w.WriteString(chartTitleXML(c.title, f.height*5, f.weight >= 700))
	}
	w.WriteString(`<c:autoTitleDeleted val="` + map[bool]string{true: "1", false: "0"}[c.title == ""] + `"/><c:plotArea><c:layout/>` + body)
	if !flat {
		sideways := len(c.plots) > 0 && c.plots[0].dir == "bar"
		scatter := len(c.plots) > 0 && c.plots[0].kind == "scatter"
		w.WriteString(c.axes[0][0].xml(1, 2, !scatter, sideways) + c.axes[0][1].xml(2, 1, false, sideways))
		if drawn[0] && drawn[1] {
			// The second pair hides its categories and puts its values across.
			cats := c.axes[1][0].xml(3, 4, !scatter, sideways)
			values := c.axes[1][1].xml(4, 3, false, sideways)
			across := map[bool]string{false: "r", true: "t"}[sideways]
			cats = strings.Replace(cats, `<c:delete val="0"/>`, `<c:delete val="1"/>`, 1)
			values = strings.Replace(values, `<c:axPos val="`+map[bool]string{false: "l", true: "b"}[sideways]+`"/>`, `<c:axPos val="`+across+`"/>`, 1)
			values = strings.Replace(values, `<c:crosses val="autoZero"/>`, `<c:crosses val="max"/>`, 1)
			w.WriteString(cats + values)
		}
		if c.area.set {
			w.WriteString(c.area.xml())
		}
	}
	w.WriteString(`</c:plotArea>`)
	if c.legend != "" {
		w.WriteString(`<c:legend><c:legendPos val="` + c.legend + `"/><c:overlay val="0"/></c:legend>`)
	}
	w.WriteString(`<c:plotVisOnly val="1"/></c:chart>`)
	frame := c.frame
	if frame.fill == "" {
		frame.fill = "FFFFFF"
	}
	if frame.line == "" {
		frame.line = "000000"
	}
	w.WriteString(frame.xml() + `<c:txPr><a:bodyPr/><a:lstStyle/><a:p><a:pPr><a:defRPr sz="1000"/></a:pPr><a:endParaRPr lang="vi-VN"/></a:p></c:txPr></c:chartSpace>`)
	return w.String()
}

func chartTitleXML(text string, size int, bold bool) string {
	b := "0"
	if bold {
		b = "1"
	}
	return `<c:title><c:tx><c:rich><a:bodyPr/><a:lstStyle/><a:p><a:r><a:rPr lang="vi-VN" sz="` + itoa(max(size, 100)) + `" b="` + b + `"/><a:t>` +
		escape(text) + `</a:t></a:r></a:p></c:rich></c:tx><c:overlay val="0"/></c:title>`
}

func (b *book) seriesXML(p plot, s series, n int) string {
	var w strings.Builder
	w.WriteString(`<c:ser><c:idx val="` + itoa(n) + `"/><c:order val="` + itoa(n) + `"/>`)
	if s.title != "" {
		w.WriteString(`<c:tx><c:strRef><c:f></c:f><c:strCache><c:ptCount val="1"/><c:pt idx="0"><c:v>` + escape(s.title) + `</c:v></c:pt></c:strCache></c:strRef></c:tx>`)
	}
	l := b.finish(s.look, n, p.kind)
	round := p.kind == "pie" || p.kind == "doughnut"
	if !round {
		w.WriteString(l.xml())
	}
	if p.kind == "line" || p.kind == "scatter" || p.kind == "radar" {
		if l.marker == "none" {
			w.WriteString(`<c:marker><c:symbol val="none"/></c:marker>`)
		} else {
			w.WriteString(`<c:marker><c:symbol val="` + [4]string{"diamond", "square", "triangle", "circle"}[n%4] +
				`"/><c:size val="5"/><c:spPr>` + paint(l.marker) + `<a:ln>` + paint(l.marker) + `</a:ln></c:spPr></c:marker>`)
		}
	}
	if round || p.kind == "bar" {
		count := 0
		if round {
			count = min(len(b.cellsOf(s.values)), 256)
		}
		for i := range max(count, 256) {
			own, ok := s.points[i]
			if i >= count && !ok {
				continue
			}
			color := n
			if round {
				color = i
			} else if own.fill == "" {
				own.fill = l.fill
			}
			w.WriteString(`<c:dPt><c:idx val="` + itoa(i) + `"/><c:invertIfNegative val="0"/><c:bubble3D val="0"/>` + b.finish(own, color, p.kind).xml() + `</c:dPt>`)
		}
	}
	if s.labels&0x17 != 0 {
		// The flags are those of [MS-XLS] 2.4.10.
		on := func(mask int) string {
			if s.labels&mask != 0 {
				return `1"/>`
			}
			return `0"/>`
		}
		w.WriteString(`<c:dLbls><c:showLegendKey val="0"/><c:showVal val="` + on(0x01) + `<c:showCatName val="` + on(0x14) +
			`<c:showSerName val="0"/><c:showPercent val="` + on(0x06) + `<c:showBubbleSize val="0"/></c:dLbls>`)
	}
	if p.kind == "scatter" {
		w.WriteString(b.numberRef(s.cats, "xVal") + b.numberRef(s.values, "yVal"))
	} else {
		w.WriteString(b.categoryRef(s.cats) + b.numberRef(s.values, "val"))
	}
	if p.kind == "line" || p.kind == "scatter" {
		w.WriteString(`<c:smooth val="0"/>`)
	}
	w.WriteString(`</c:ser>`)
	return w.String()
}

// xml writes one axis of a chart.
func (a axisLook) xml(id, other int, categories, sideways bool) string {
	tag, pos := "valAx", "l"
	if categories {
		tag = "catAx"
	}
	if (id == 1) != sideways {
		pos = "b"
	}
	var w strings.Builder
	w.WriteString("<c:" + tag + `><c:axId val="` + itoa(id) + `"/><c:scaling><c:orientation val="minMax"/>`)
	if a.max != "" {
		w.WriteString(`<c:max val="` + a.max + `"/>`)
	}
	if a.min != "" {
		w.WriteString(`<c:min val="` + a.min + `"/>`)
	}
	w.WriteString(`</c:scaling><c:delete val="0"/><c:axPos val="` + pos + `"/>`)
	if a.grid {
		w.WriteString(`<c:majorGridlines><c:spPr><a:ln w="3175">` + paint("000000") + `</a:ln></c:spPr></c:majorGridlines>`)
	}
	if a.title != "" {
		w.WriteString(chartTitleXML(a.title, 1000, true))
	}
	w.WriteString(`<c:numFmt formatCode="General" sourceLinked="1"/><c:majorTickMark val="out"/><c:minorTickMark val="none"/><c:tickLblPos val="nextTo"/><c:spPr><a:ln w="3175">` +
		paint("000000") + `</a:ln></c:spPr><c:crossAx val="` + itoa(other) + `"/><c:crosses val="autoZero"/></c:` + tag + ">")
	return w.String()
}

// words gives a cell as text for the name of a series.
func (c cell) words() string {
	if c.kind == 'n' {
		return strconv.FormatFloat(c.num, 'g', 12, 64)
	}
	return c.text
}

// cellsOf gives the cells of an area of a sheet, row by row.
func (b *book) cellsOf(a area) []cell {
	if !a.set || a.sheet < 0 || a.sheet >= len(b.sheets) {
		return nil
	}
	height, width := a.row2-a.row1+1, a.col2-a.col1+1
	if height <= 0 || width <= 0 || height*width > 100000 {
		return nil
	}
	b.spend(height * width)
	sheet := b.sheets[a.sheet]
	out := make([]cell, 0, height*width)
	for row := a.row1; row <= a.row2; row++ {
		for col := a.col1; col <= a.col2; col++ {
			out = append(out, sheet.cells[coord{row, col}])
		}
	}
	return out
}

func (b *book) numberRef(a area, tag string) string {
	inner := b.numRefXML(a)
	if inner == "" {
		return ""
	}
	return "<c:" + tag + ">" + inner + "</c:" + tag + ">"
}

// numRefXML writes the numbers of a range of a sheet with the values the file
// saved, which a reader needs to draw the chart before it calculates.
func (b *book) numRefXML(a area) string {
	var points strings.Builder
	values := b.cellsOf(a)
	code := ""
	for i, c := range values {
		if c.kind != 'n' || value(c.num) == "" {
			continue
		}
		points.WriteString(`<c:pt idx="` + itoa(i) + `"><c:v>` + value(c.num) + `</c:v></c:pt>`)
		if code == "" && c.xf < len(b.xfs) {
			code = b.formats[b.xfs[c.xf].format]
		}
	}
	if points.Len() == 0 {
		return ""
	}
	if code == "" {
		code = "General"
	}
	return `<c:numRef><c:f>` + escape(a.text(b)) + `</c:f><c:numCache><c:formatCode>` + escape(code) + `</c:formatCode><c:ptCount val="` +
		itoa(len(values)) + `"/>` + points.String() + `</c:numCache></c:numRef>`
}

// categoryRef writes the names of the categories of a series, as text when some
// cells hold text and as numbers when none does.
func (b *book) categoryRef(a area) string {
	values := b.cellsOf(a)
	if !slices.ContainsFunc(values, func(c cell) bool { return c.kind == 's' }) {
		return b.numberRef(a, "cat")
	}
	var points strings.Builder
	for i, c := range values {
		if text := c.words(); text != "" {
			points.WriteString(`<c:pt idx="` + itoa(i) + `"><c:v>` + escape(text) + `</c:v></c:pt>`)
		}
	}
	return `<c:cat><c:strRef><c:f>` + escape(a.text(b)) + `</c:f><c:strCache><c:ptCount val="` +
		itoa(len(values)) + `"/>` + points.String() + `</c:strCache></c:strRef></c:cat>`
}
