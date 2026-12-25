package drawml

import (
	"encoding/xml"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// Charts: the part is copied, then changed so that the renderer draws it — one
// type, colours of rgb, categories as text, names in a cache — and cleaned of
// everything that would make a reader fetch something.

// chartKinds are the elements of a plot area that hold a chart.
var chartKinds = map[string]bool{
	"barChart": true, "bar3DChart": true, "lineChart": true, "line3DChart": true, "pieChart": true,
	"pie3DChart": true, "doughnutChart": true, "areaChart": true, "area3DChart": true, "scatterChart": true,
	"bubbleChart": true, "radarChart": true, "ofPieChart": true, "surfaceChart": true, "surface3DChart": true,
	"stockChart": true, "histogramChart": true, "waterfallChart": true, "funnelChart": true, "treemapChart": true,
}

// chart writes the chart of a graphicFrame at its place on the page.
func (c *Context) chart(n, gd *ooxml.Node, box Box) error {
	rel, ok := c.Rels[gd.Kid("chart").RID("id")]
	if !ok || rel.Type != "chart" {
		return nil
	}
	root, err := c.File.XML(rel.Target)
	if err != nil {
		if err == ooxml.ErrTooBig {
			return err
		}
		return nil // a broken chart prints as nothing
	}
	chart := c.chartCopy(root)
	if chart == nil || !c.chartPlot(chart) {
		return nil
	}
	if chart.Kid("spPr") == nil {
		// A chart area is white unless it says otherwise, and the page behind it
		// is not always light.
		chart.Kids = put(chart.Kids, "spPr", solidPr("FFFFFF"), "chart")
	}
	c.spellOut(chart)
	if c.Doc.Minor == "" { // shortcut: one font for all charts of a document
		c.Doc.Minor = c.Theme.Minor
	}
	// Text of a chart is the text colour of the slide, which a dark one has light.
	if ink, _, ok := c.Theme.Color(&ooxml.Node{Name: "schemeClr", Attrs: []xml.Attr{{Name: xml.Name{Local: "val"}, Value: "tx1"}}}, c.Roles, ""); ok && ink != "000000" {
		inkChart(chart, ink)
	}
	if pr := chart.Kid("spPr"); c.Cells != nil && pr.Kid("ln") == nil { // Excel's own line, that a slide has not
		pr.Kids = append(pr.Kids, &ooxml.Node{Name: "ln", Kids: solidPr("868686").Kids})
	}
	c.add("", c.framePage(box, c.inline(box, c.Doc.Chart([]byte(chartXML(chart))))))
	return nil
}

// spellOut writes into the part what PowerPoint and Excel only imply: the size
// of the text on a slide, the title of a chart of one series and the format of
// its data labels.
func (c *Context) spellOut(root *ooxml.Node) {
	chart := root.Kid("chart")
	base := int64(1000) // Excel's, as Word's
	if c.Cells == nil {
		base = 1800 // PowerPoint's
		if root.Kid("txPr") == nil {
			root.Kids = put(root.Kids, "txPr", textPr(base, false), "chart", "spPr")
		}
	}
	if v := sizeOf(root.Kid("txPr")); v > 0 {
		base = v
	}

	var series []*ooxml.Node
	for _, kind := range chart.Kid("plotArea").Kids {
		if strings.HasSuffix(kind.Name, "Ax") {
			greyLines(kind)
		}
		if !chartKinds[kind.Name] {
			continue
		}
		for _, ser := range kind.All("ser") {
			series = append(series, ser)
			c.labelFormat(chart.Kid("plotArea"), kind, ser)
		}
	}

	title, deleted := chart.Kid("title"), chart.Kid("autoTitleDeleted")
	name := ""
	if len(series) == 1 {
		name = textOf(series[0].Kid("tx", "strRef", "strCache", "pt", "v"))
	}
	auto := name != "" && name != "Series1" && deleted != nil && !deleted.Bool("val", true)
	if title == nil && auto {
		title = &ooxml.Node{Name: "title"}
		chart.Kids = append([]*ooxml.Node{title}, chart.Kids...)
	}
	if title == nil {
		return
	}
	if len(series) > 1 {
		name = "Chart Title" // what Office shows until someone types one
	}
	if tx := title.Kid("tx"); tx == nil && name != "" && !deleted.Bool("val", false) {
		title.Kids = append([]*ooxml.Node{{Name: "tx", Kids: []*ooxml.Node{strRef("A1", []string{name})}}}, title.Kids...)
	}
	// A title is bold and a fifth larger than the text around it.
	if c.Cells == nil && sizeOf(title) == 0 && title.Kid("txPr") == nil {
		title.Kids = append(title.Kids, textPr(base*6/5, true))
	}
	bodyFont(title)
}

// greyLines gives an axis and its grid the grey that Office draws them in when
// the file does not say.
func greyLines(axis *ooxml.Node) {
	spPr := &ooxml.Node{Name: "spPr", Kids: []*ooxml.Node{{Name: "ln",
		Attrs: []xml.Attr{{Name: xml.Name{Local: "w"}, Value: "9525"}}, Kids: []*ooxml.Node{solidColour("868686")}}}}
	if grid := axis.Kid("majorGridlines"); grid != nil && grid.Kid("spPr") == nil {
		grid.Kids = append(grid.Kids, spPr)
	}
	if axis.Kid("spPr") == nil {
		axis.Kids = put(axis.Kids, "spPr", spPr, "tickLblPos", "minorTickMark", "majorTickMark", "numFmt", "title", "majorGridlines", "axPos")
	}
}

// bodyFont writes the font of the theme into a title that names none.
func bodyFont(n *ooxml.Node) {
	for _, k := range n.Kids {
		if (k.Name == "defRPr" || k.Name == "rPr") && k.Kid("latin") == nil {
			k.Kids = append(k.Kids, &ooxml.Node{Name: "latin", Attrs: []xml.Attr{{Name: xml.Name{Local: "typeface"}, Value: "+mn-lt"}}})
		}
		bodyFont(k)
	}
}

// labelFormat gives the numbers of a series the format of their labels, which
// is where the renderer reads it. An axis linked to the cells keeps theirs.
func (c *Context) labelFormat(plot, kind, ser *ooxml.Node) {
	format := ser.Kid("dLbls", "numFmt")
	if format == nil {
		format = kind.Kid("dLbls", "numFmt")
	}
	code := format.Attr("formatCode")
	cache := ser.Kid("val", "numRef", "numCache")
	if code == "" || format.Bool("sourceLinked", false) || cache == nil {
		return
	}
	old := textOf(cache.Kid("formatCode"))
	if old == "" {
		old = "General"
	}
	for _, axis := range plot.All("valAx") {
		if own := axis.Kid("numFmt"); own == nil || own.Bool("sourceLinked", true) {
			linked := &ooxml.Node{Name: "numFmt", Attrs: []xml.Attr{
				{Name: xml.Name{Local: "formatCode"}, Value: old}, {Name: xml.Name{Local: "sourceLinked"}, Value: "0"}}}
			axis.Kids = put(axis.Kids, "numFmt", linked, "axId", "scaling", "delete", "axPos", "majorGridlines", "title")
		}
	}
	cache.Kids = put(cache.Kids, "formatCode", &ooxml.Node{Name: "formatCode", Text: code})
	if cache.Kids[len(cache.Kids)-1].Name == "formatCode" { // it stands first
		cache.Kids = append(cache.Kids[len(cache.Kids)-1:], cache.Kids[:len(cache.Kids)-1]...)
	}
}

// textPr is a c:txPr of one size.
func textPr(size int64, bold bool) *ooxml.Node {
	run := &ooxml.Node{Name: "defRPr", Attrs: []xml.Attr{{Name: xml.Name{Local: "sz"}, Value: num(size)}}}
	if bold {
		run.Attrs = append(run.Attrs, xml.Attr{Name: xml.Name{Local: "b"}, Value: "1"})
	}
	p := &ooxml.Node{Name: "p", Kids: []*ooxml.Node{{Name: "pPr", Kids: []*ooxml.Node{run}}}}
	return &ooxml.Node{Name: "txPr", Kids: []*ooxml.Node{{Name: "bodyPr"}, p}}
}

// sizeOf is the first text size that a node holds, 0 when it names none.
func sizeOf(n *ooxml.Node) int64 {
	if n == nil {
		return 0
	}
	if n.Name == "defRPr" || n.Name == "rPr" {
		if v := intOf(n, "sz", 0); v > 0 {
			return v
		}
	}
	for _, k := range n.Kids {
		if v := sizeOf(k); v > 0 {
			return v
		}
	}
	return 0
}

// inkChart gives the colour to the text of a chart that names none. The
// renderer reads it from the title and the data labels only.
func inkChart(n *ooxml.Node, ink string) {
	switch n.Name {
	case "spPr":
		return
	case "rPr", "defRPr":
		if fillOf(n) == nil {
			n.Kids = append([]*ooxml.Node{solidColour(ink)}, n.Kids...)
		}
	case "dLbls":
		if n.Kid("txPr") == nil {
			one := func(name string, kid *ooxml.Node) *ooxml.Node {
				return &ooxml.Node{Name: name, Kids: []*ooxml.Node{kid}}
			}
			txPr := one("txPr", &ooxml.Node{Name: "bodyPr"})
			txPr.Kids = append(txPr.Kids, one("p", one("pPr", &ooxml.Node{Name: "defRPr"})))
			n.Kids = put(n.Kids, "txPr", txPr, "delete", "numFmt", "spPr")
		}
	}
	for _, k := range n.Kids {
		inkChart(k, ink)
	}
}

// chartCopy rebuilds a chart part with colours of rgb and no link outside.
func (c *Context) chartCopy(n *ooxml.Node) *ooxml.Node {
	if n == nil {
		return nil
	}
	switch n.Name {
	case "externalData", "printSettings", "pivotSource", "userShapes", "clrMapOvr", "extLst":
		return nil
	case "srgbClr", "schemeClr", "sysClr", "prstClr", "scrgbClr", "hslClr":
		rgb, alpha, ok := c.Theme.Color(n, c.Roles, "")
		if !ok {
			return nil
		}
		out := &ooxml.Node{Name: "srgbClr", Attrs: []xml.Attr{{Name: xml.Name{Local: "val"}, Value: rgb}}}
		if alpha < 1 {
			out.Kids = []*ooxml.Node{{Name: "alpha", Attrs: []xml.Attr{{Name: xml.Name{Local: "val"}, Value: num(int64(alpha * 100000))}}}}
		}
		return out
	}
	out := &ooxml.Node{Name: n.Name, Text: n.Text}
	for _, a := range n.Attrs {
		if a.Name.Space == "" && a.Name.Local != "" && len(a.Value) < 200 {
			out.Attrs = append(out.Attrs, a)
		}
	}
	for _, k := range n.Kids {
		if kk := c.chartCopy(k); kk != nil {
			out.Kids = append(out.Kids, kk)
		}
	}
	return out
}

// chartPlot keeps the first type of the plot area and fits the series to it. It
// says whether anything is left to draw.
func (c *Context) chartPlot(root *ooxml.Node) bool {
	plot := root.Kid("chart", "plotArea")
	if plot == nil {
		return false
	}
	var kind, layout, spPr, table *ooxml.Node
	var lines, axes []*ooxml.Node
	for _, k := range plot.Kids {
		switch {
		case chartKinds[k.Name]:
			// shortcut: docxide draws one type and lines over it, so a chart of
			// two other types keeps the first.
			if k.Name == "lineChart" {
				lines = append(lines, k)
			} else if kind == nil {
				kind = k
			}
		case axisNames[k.Name]:
			axes = append(axes, k)
		case k.Name == "layout":
			layout = k
		case k.Name == "spPr":
			spPr = k
		case k.Name == "dTable":
			table = k
		}
	}
	plot.Kids = nil
	if layout != nil {
		plot.Kids = append(plot.Kids, layout)
	}
	count := 0
	for _, k := range append([]*ooxml.Node{kind}, lines...) {
		if k != nil && c.chartSeries(k, count) {
			plot.Kids = append(plot.Kids, k)
			count += len(k.All("ser"))
		}
	}
	if count == 0 {
		return false
	}
	plot.Kids = append(plot.Kids, axes...)
	for _, k := range []*ooxml.Node{table, spPr} {
		if k != nil {
			plot.Kids = append(plot.Kids, k)
		}
	}
	return true
}

// chartSeries names and colours the series, and makes the categories text.
// before is how many series the chart has already.
func (c *Context) chartSeries(kind *ooxml.Node, before int) bool {
	accents := c.accents()
	series := kind.All("ser")
	out := series[:0]
	for i, ser := range series {
		if !c.fixSeries(ser, before+i+1, accents[(before+i)%len(accents)]) {
			continue
		}
		switch kind.Name {
		case "pieChart", "pie3DChart", "doughnutChart", "ofPieChart":
			for _, pt := range ser.Kid("val", "numRef", "numCache").All("pt") { // a slice is as wide as its size
				if v := pt.Kid("v"); v != nil {
					v.Text = strings.TrimPrefix(v.Text, "-")
				}
			}
			if vary := kind.Kid("varyColors"); vary == nil || vary.Bool("val", true) {
				pieColours(ser, accents)
			}
		case "lineChart", "scatterChart", "radarChart", "bubbleChart":
			if kind.Name == "scatterChart" || kind.Name == "bubbleChart" {
				countAlong(ser)
			}
			if kind.Name == "bubbleChart" {
				break
			}
			if m := ser.Kid("marker"); m == nil {
				ser.Kids = put(ser.Kids, "marker", &ooxml.Node{Name: "marker", Kids: []*ooxml.Node{solidPr(accents[(before+i)%len(accents)])}}, "spPr")
			} else if m.Kid("spPr") == nil {
				m.Kids = append(m.Kids, solidPr(accents[(before+i)%len(accents)]))
			}
		}
		out = append(out, ser)
	}
	kind.Kids = keepSeries(kind.Kids, out)
	return len(out) > 0
}

// countAlong puts the points of a series at 1, 2, 3 when it names them with
// words, or not at all, as Office does.
func countAlong(ser *ooxml.Node) {
	x := ser.Kid("xVal")
	if x.Kid("numRef") != nil || x.Kid("numLit") != nil {
		return
	}
	var at []string
	for _, kind := range [][]string{{"numRef", "numCache"}, {"numLit"}} {
		for _, pt := range ser.Kid("yVal").Kid(kind...).All("pt") {
			at = append(at, num(pt.Int("idx", 0)+1))
		}
	}
	ref := strRef("A1", at)
	ref.Name, ref.Kids[1].Name = "numRef", "numCache"
	ser.Kids = put(ser.Kids, "xVal", &ooxml.Node{Name: "xVal", Kids: []*ooxml.Node{ref}}, "idx", "order", "tx", "spPr", "marker", "dPt", "dLbls", "trendline", "errBars")
}

// pieColours gives the slices that have no colour of their own the next accent.
func pieColours(ser *ooxml.Node, accents []string) {
	have := map[string]*ooxml.Node{}
	for _, d := range ser.All("dPt") {
		have[d.Kid("idx").Attr("val")] = d
	}
	var points []*ooxml.Node
	for i := range min(1024, len(ser.Kid("val", "numRef", "numCache").All("pt"))+len(ser.Kid("val", "numLit").All("pt"))) {
		n := strconv.Itoa(i)
		d := have[n]
		if d == nil {
			d = &ooxml.Node{Name: "dPt", Kids: []*ooxml.Node{{Name: "idx", Attrs: []xml.Attr{{Name: xml.Name{Local: "val"}, Value: n}}}}}
		}
		if fillOf(d.Kid("spPr")) == nil {
			d.Kids = put(d.Kids, "spPr", painted(d.Kid("spPr"), accents[i%len(accents)]), "idx", "invertIfNegative", "marker", "bubble3D", "explosion")
		}
		points = append(points, d)
	}
	ser.Kids = slices.DeleteFunc(ser.Kids, func(k *ooxml.Node) bool { return k.Name == "dPt" })
	at := 0
	for i, k := range ser.Kids {
		if slices.Contains([]string{"idx", "order", "tx", "spPr", "explosion"}, k.Name) {
			at = i + 1
		}
	}
	ser.Kids = slices.Insert(ser.Kids, at, points...)
}

func (c *Context) accents() []string {
	var out []string
	for i := 1; i <= 6; i++ {
		if v := c.Theme.Colors["accent"+strconv.Itoa(i)]; v != "" {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return []string{"4472C4", "ED7D31", "A5A5A5", "FFC000", "5B9BD5", "70AD47"}
	}
	return out
}

// fixSeries gives one series a name, a colour and text categories.
func (c *Context) fixSeries(ser *ooxml.Node, index int, accent string) bool {
	c.refill(ser)
	points := 0
	for _, name := range []string{"val", "yVal"} { // yVal: of points in a plane
		points += len(ser.Kid(name, "numRef", "numCache").All("pt")) + len(ser.Kid(name, "numLit").All("pt"))
	}
	if points == 0 {
		return false
	}
	name := ""
	if tx := ser.Kid("tx"); tx != nil {
		name = textOf(tx.Kid("v"))
		if name == "" {
			name = textOf(tx.Kid("strRef", "strCache", "pt", "v"))
		}
	} else {
		name = "Series" + strconv.Itoa(index)
	}
	tx := &ooxml.Node{Name: "tx", Kids: []*ooxml.Node{strRef("B"+strconv.Itoa(index), []string{name})}}
	ser.Kids = put(ser.Kids, "tx", tx, "idx", "order")

	if rgb, ok := pointsColour(ser); ok {
		accent = rgb
		ser.Kids = put(ser.Kids, "spPr", painted(ser.Kid("spPr"), rgb), "tx", "idx", "order")
	}
	if spPr := ser.Kid("spPr"); fillOf(spPr) == nil {
		ser.Kids = put(ser.Kids, "spPr", painted(ser.Kid("spPr"), accent), "tx", "idx", "order")
	}

	if cat := ser.Kid("cat"); cat != nil {
		if ref := c.category(cat); ref != nil {
			ser.Kids = put(ser.Kids, "cat", &ooxml.Node{Name: "cat", Kids: []*ooxml.Node{ref}},
				"dLbls", "tx", "spPr", "order", "idx")
		}
	}
	return true
}

// refill gives a series the values that its file leaves to the cells they stand
// in: programs other than Excel often write no copy of them.
func (c *Context) refill(ser *ooxml.Node) {
	if c.Cells == nil {
		return
	}
	for _, name := range []string{"tx", "cat", "val", "xVal", "yVal", "bubbleSize"} {
		in := ser.Kid(name)
		for _, kind := range []string{"numRef", "strRef"} {
			ref := in.Kid(kind)
			if ref == nil || len(ref.Kid(kind[:3]+"Cache").All("pt")) > 0 {
				continue
			}
			values, format, numbers := c.Cells(textOf(ref.Kid("f")))
			if len(values) == 0 || !numbers && name != "tx" && name != "cat" {
				continue
			}
			node := strRef(textOf(ref.Kid("f")), values)
			if numbers && name != "tx" {
				node.Name = "numRef"
				cache := node.Kids[1]
				cache.Name = "numCache"
				cache.Kids = slices.DeleteFunc(cache.Kids, func(k *ooxml.Node) bool { return k.Name == "pt" && textOf(k.Kid("v")) == "" })
				cache.Kids = append([]*ooxml.Node{{Name: "formatCode", Text: format}}, cache.Kids...)
			}
			in.Kids = []*ooxml.Node{node}
		}
	}
}

// solidPr is a shape with one solid colour.
func solidPr(rgb string) *ooxml.Node {
	return &ooxml.Node{Name: "spPr", Kids: []*ooxml.Node{{
		Name: "solidFill",
		Kids: []*ooxml.Node{{Name: "srgbClr", Attrs: []xml.Attr{{Name: xml.Name{Local: "val"}, Value: rgb}}}},
	}}}
}

// painted gives the shape of a series a fill of rgb, in place of the fill it
// had; its line and the rest of what it says are kept.
func painted(spPr *ooxml.Node, rgb string) *ooxml.Node {
	if spPr == nil {
		return solidPr(rgb)
	}
	sf := &ooxml.Node{Name: "solidFill",
		Kids: []*ooxml.Node{{Name: "srgbClr", Attrs: []xml.Attr{{Name: xml.Name{Local: "val"}, Value: rgb}}}}}
	kids := []*ooxml.Node{sf}
	for _, k := range spPr.Kids {
		if slices.Contains(fillNames[:], k.Name) {
			continue
		}
		kids = append(kids, k)
	}
	spPr.Kids = kids
	return spPr
}

// pointsColour gives the colour that every point of a series shares, so that a
// series drawn in that colour looks like the points it stands for.
func pointsColour(ser *ooxml.Node) (string, bool) {
	want, seen := "", 0
	for _, d := range ser.All("dPt") {
		rgb := fillOf(d.Kid("spPr")).Kid("srgbClr").Attr("val")
		if rgb == "" || seen > 0 && rgb != want {
			return "", false
		}
		want, seen = rgb, seen+1
	}
	return want, seen > 1
}

// category turns the numbers of a category axis into the text they show.
func (c *Context) category(cat *ooxml.Node) *ooxml.Node {
	if ref := cat.Kid("strRef"); ref != nil {
		cache := ref.Kid("strCache")
		var out []string
		for _, pt := range cache.All("pt") {
			out = append(out, textOf(pt.Kid("v")))
		}
		if len(out) == 0 {
			return nil
		}
		return strRef("A1", out)
	}
	ref := cat.Kid("numRef")
	lit := cat.Kid("numLit")
	cache := ref.Kid("numCache")
	if cache == nil {
		cache = lit
	}
	if cache == nil {
		return nil
	}
	code := textOf(cache.Kid("formatCode"))
	var out []string
	for _, pt := range cache.All("pt") {
		out = append(out, formatNumber(code, textOf(pt.Kid("v"))))
	}
	if len(out) == 0 {
		return nil
	}
	return strRef("A1", out)
}

// strRef writes a reference whose values are already known, which is what the
// renderer reads a name or a category from.
func strRef(ref string, values []string) *ooxml.Node {
	var pts []*ooxml.Node
	for i, v := range values {
		pts = append(pts, &ooxml.Node{Name: "pt",
			Attrs: []xml.Attr{{Name: xml.Name{Local: "idx"}, Value: strconv.Itoa(i)}},
			Kids:  []*ooxml.Node{{Name: "v", Text: v}},
		})
	}
	return &ooxml.Node{Name: "strRef", Kids: []*ooxml.Node{
		{Name: "f", Text: ref},
		{Name: "strCache", Kids: append([]*ooxml.Node{
			{Name: "ptCount", Attrs: []xml.Attr{{Name: xml.Name{Local: "val"}, Value: strconv.Itoa(len(values))}}},
		}, pts...)},
	}}
}

// keepSeries writes the series that are left, in their place.
func keepSeries(kids, series []*ooxml.Node) []*ooxml.Node {
	out := make([]*ooxml.Node, 0, len(kids))
	done := false
	for _, k := range kids {
		if k.Name != "ser" {
			out = append(out, k)
			continue
		}
		if !done {
			out = append(out, series...)
			done = true
		}
	}
	return out
}

// put puts one child in place of those of its name, or after the last of after
// when there is none, so that the order of the elements stays right.
func put(kids []*ooxml.Node, name string, node *ooxml.Node, after ...string) []*ooxml.Node {
	out := make([]*ooxml.Node, 0, len(kids)+1)
	placed := false
	for _, k := range kids {
		if k.Name != name {
			out = append(out, k)
			continue
		}
		if !placed {
			out = append(out, node)
			placed = true
		}
	}
	if placed {
		return out
	}
	at := -1
	for i, k := range out {
		for _, a := range after {
			if k.Name == a {
				at = i
			}
		}
	}
	out = append(out, nil)
	copy(out[at+2:], out[at+1:])
	out[at+1] = node
	return out
}

// formatNumber shows a value of a category axis the way the file said.
func formatNumber(code, raw string) string {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || code == "" || strings.EqualFold(code, "General") {
		return raw
	}
	if isDateCode(code) {
		return formatDate(code, v)
	}
	decimals := 0
	if i := strings.IndexByte(code, '.'); i >= 0 {
		for _, r := range code[i+1:] {
			if r == '0' || r == '#' {
				decimals++
				continue
			}
			break
		}
	}
	percent := strings.Contains(code, "%")
	if percent {
		v *= 100
	}
	digits := strconv.FormatFloat(v, 'f', int(min(decimals, 8)), 64)
	if strings.Contains(code, ",") {
		if i := strings.IndexByte(digits, '.'); i >= 0 {
			digits = group(digits[:i]) + digits[i:]
		} else {
			digits = group(digits)
		}
	}
	prefix, skip := "", false
	for _, r := range code {
		if skip { // the sign after _ or * is only a width or a filling
			skip = false
			continue
		}
		if skip = r == '_' || r == '*'; skip {
			continue
		}
		if r == '0' || r == '#' || r == ',' || r == '.' || r == '%' {
			break
		}
		if r != '"' && r != '\\' && r != ' ' {
			prefix += string(r)
		}
	}
	if percent {
		return prefix + digits + "%"
	}
	return prefix + digits
}

// group puts commas in the thousands of a number.
func group(s string) string {
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 && c >= '0' && c <= '9' {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

// isDateCode says whether a format of numbers shows a day rather than a count.
func isDateCode(code string) bool {
	low := strings.ToLower(code)
	if low == "" || strings.Contains(low, "general") || strings.ContainsAny(low, "0#") {
		return false
	}
	return strings.ContainsAny(low, "ydhsm")
}

// formatDate shows a serial number of a day as the file's pattern.
func formatDate(code string, serial float64) string {
	days := int(math.Floor(serial))
	when := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, days)
	low := strings.ToLower(code)
	out := low
	parts := []struct{ from, to, format string }{
		{"yyyy", "\x00Y", "2006"}, {"yy", "\x00y", "06"},
		{"dd", "\x00D", "02"}, {"d", "\x00d", "2"},
		{"mmmm", "\x00M", "January"}, {"mmm", "\x01M", "Jan"}, {"mm", "\x02M", "01"}, {"m", "\x03M", "1"},
	}
	for _, p := range parts {
		out = strings.ReplaceAll(out, p.from, p.to)
	}
	for _, p := range parts { // on its own, as "December" has letters of the pattern
		out = strings.ReplaceAll(out, p.to, when.Format(p.format))
	}
	return out
}

// chartXML writes a chart part: the prefixes are fixed, so no part is fetched.
func chartXML(root *ooxml.Node) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	writeChart(&b, nil, root, true)
	return b.String()
}

func writeChart(b *strings.Builder, parent, n *ooxml.Node, first bool) {
	prefix := "c:"
	if drawNames[n.Name] {
		prefix = "a:"
	}
	b.WriteString("<" + prefix + n.Name)
	if first {
		b.WriteString(` xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"`)
	}
	for _, a := range n.Attrs {
		b.WriteString(` ` + a.Name.Local + `="` + esc(a.Value) + `"`)
	}
	if len(n.Kids) == 0 && n.Text == "" {
		b.WriteString(`/>`)
		return
	}
	b.WriteString(`>`)
	if len(n.Kids) == 0 {
		b.WriteString(esc(n.Text))
	}
	for _, k := range n.Kids {
		writeChart(b, n, k, false)
	}
	b.WriteString("</" + prefix + n.Name + ">")
}

// drawNames are the elements of a chart that belong to DrawingML.
var axisNames = map[string]bool{"catAx": true, "valAx": true, "dateAx": true, "serAx": true}

var drawNames = map[string]bool{
	"noFill": true, "solidFill": true, "gradFill": true, "gsLst": true, "gs": true, "lin": true,
	"blipFill": true, "blip": true, "stretch": true, "fillRect": true, "pattFill": true, "fgClr": true,
	"bgClr": true, "srgbClr": true, "schemeClr": true, "sysClr": true, "prstClr": true, "scrgbClr": true,
	"hslClr": true, "alpha": true, "alphaMod": true, "tint": true, "shade": true, "lumMod": true, "lumOff": true,
	"satMod": true, "satOff": true, "hueMod": true, "hueOff": true, "inv": true, "gray": true, "ln": true,
	"prstDash": true, "headEnd": true, "tailEnd": true, "round": true, "bevel": true, "miter": true,
	"bodyPr": true, "lstStyle": true, "p": true, "r": true, "t": true, "rPr": true, "pPr": true,
	"defRPr": true, "defPPr": true, "endParaRPr": true, "lvl1pPr": true, "lvl2pPr": true, "lvl3pPr": true,
	"lvl4pPr": true, "lvl5pPr": true, "buChar": true, "buNone": true, "buAutoNum": true, "buClr": true,
	"buSzPct": true, "buFont": true, "latin": true, "ea": true, "cs": true, "sym": true, "hlinkClick": true,
	"effectLst": true, "effectDag": true, "xfrm": true, "off": true, "ext": true, "custGeom": true,
	"prstGeom": true, "avLst": true, "gd": true, "rect": true, "pathLst": true, "path": true, "moveTo": true,
	"lnTo": true, "close": true, "fontRef": true, "lnRef": true, "fillRef": true, "effectRef": true,
	"srcRect": true, "uFillTx": true, "uLnTx": true, "uFill": true, "uLn": true, "tile": true,
}
