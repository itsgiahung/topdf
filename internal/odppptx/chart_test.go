package odppptx

import (
	"strings"
	"testing"
)

func TestCombinedChart(t *testing.T) {
	nodes := 10000
	root, err := parse([]byte(`<c xmlns:chart="c" xmlns:table="t" xmlns:office="o" xmlns:text="x">`+
		`<chart:chart chart:class="chart:bar"><chart:plot-area>`+
		`<chart:axis><chart:categories table:cell-range-address="local-table.$A$2:.$A$3"/></chart:axis>`+
		`<chart:series chart:values-cell-range-address="local-table.$B$2:.$B$3" chart:label-cell-address="local-table.$B$1"/>`+
		`<chart:series chart:class="chart:line" chart:attached-axis="secondary-y" chart:values-cell-range-address="local-table.$B$2:.$B$3"/>`+
		`</chart:plot-area><table:table>`+
		`<table:table-row><table:table-cell/><table:table-cell><text:p>Mid</text:p></table:table-cell></table:table-row>`+
		`<table:table-row><table:table-cell><text:p>6A</text:p></table:table-cell><table:table-cell office:value="6.5"/></table:table-row>`+
		`<table:table-row><table:table-cell><text:p>6B</text:p></table:table-cell><table:table-cell office:value="7"/></table:table-row>`+
		`</table:table></chart:chart></c>`), &nodes)
	if err != nil {
		t.Fatal(err)
	}
	chart := root.find("chart:chart")
	got := string((&doc{sheet: map[string]*nd{}, cache: map[string]chain{}}).chartPart(chart, chart.find("table:table")))
	for _, want := range []string{"<c:barChart>", "<c:lineChart>", `<c:axId val="4"/>`, "<c:v>Mid</c:v>", "<c:v>6B</c:v>", "<c:v>7</c:v>"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
}

func TestNestedListKeepsStyle(t *testing.T) {
	nodes := 10000
	n, err := parse([]byte(`<b xmlns:text="x"><text:list text:style-name="L"><text:list-item><text:list><text:list-item>`+
		`<text:p>a</text:p></text:list-item></text:list></text:list-item></text:list></b>`), &nodes)
	if err != nil {
		t.Fatal(err)
	}
	level := &nd{name: "list-level-style-bullet", attr: map[string]string{"text:level": "2", "text:bullet-char": "–"}}
	p := &page{d: &doc{sheet: map[string]*nd{"L": {name: "list-style", kids: []*nd{level}}}, cache: map[string]chain{}}, s: &outSlide{}}
	var b strings.Builder
	shown := false
	p.flow(n, &b, -1, "", textCtx{}, &shown)
	if !strings.Contains(b.String(), `<a:buChar char="–"/>`) {
		t.Error(b.String())
	}
}
