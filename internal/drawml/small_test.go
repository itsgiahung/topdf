package drawml

import (
	"testing"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

func TestSmallHelpers(t *testing.T) {
	for in, want := range map[string]string{"12": "12", "1234567": "1,234,567", "-1234": "-1,234"} {
		if got := group(in); got != want {
			t.Errorf("group(%s) = %s, want %s", in, got, want)
		}
	}
	for code, want := range map[string]string{
		"dd/mm/yyyy": "02/01/2026", "d-mmm-yy": "2-Jan-26", "mmmm yyyy": "January 2026", "m/d": "1/2",
	} {
		if got := formatDate(code, 46024); got != want {
			t.Errorf("formatDate(%s) = %s, want %s", code, got, want)
		}
	}
	box := Box{X: 1, Y: 2, W: 10, H: 20}
	for i, want := range []Box{{1, 2, 0, 20}, {1, 2, 10, 0}, {11, 2, 0, 20}, {1, 22, 10, 0}} {
		if got := edgeBox(box, i); got != want {
			t.Errorf("edge %d = %v, want %v", i, got, want)
		}
	}
}

// A chart on a dark slide takes the slide's ink for text that names no colour.
func TestInkChart(t *testing.T) {
	chart := &ooxml.Node{Name: "chartSpace", Kids: []*ooxml.Node{
		{Name: "spPr", Kids: []*ooxml.Node{{Name: "rPr"}}},
		{Name: "defRPr"},
		{Name: "dLbls", Kids: []*ooxml.Node{{Name: "showVal"}}},
	}}
	inkChart(chart, "FF0000")
	if len(chart.Kids[0].Kids[0].Kids) != 0 {
		t.Error("the fill of a shape was taken for text")
	}
	if chart.Kids[1].Kid("solidFill") == nil {
		t.Error("text got no ink")
	}
	if chart.Kids[2].Kid("txPr", "p", "pPr", "defRPr", "solidFill") == nil {
		t.Error("data labels got no ink")
	}
}
