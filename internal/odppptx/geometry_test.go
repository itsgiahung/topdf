package odppptx

import (
	"strings"
	"testing"
)

// Each way of writing an outline gives the steps that it says, and no more.
func TestOutlines(t *testing.T) {
	pl := place{w: 1000, h: 1000, ow: 1000, oh: 1000, m: noAff}
	const view = "0 0 100 100"
	for name, c := range map[string]struct {
		got                  string
		moves, lines, curves int
	}{
		"points closed":   {pointsGeom("0,0 100,0 50,100", view, true, pl), 1, 2, 0},
		"points no view":  {pointsGeom("10,10 20,30", "", false, pl), 1, 1, 0},
		"points odd":      {pointsGeom("1,2 3", view, false, pl), 0, 0, 0},
		"points flat":     {pointsGeom("1,1 1,1", "", false, pl), 0, 0, 0},
		"enhanced":        {enhancedGeom("M 0 0 L 100 0 100 100 C 1 2 3 4 5 6 Q 1 2 3 4 Z N", view, pl), 1, 2, 2},
		"enhanced cut":    {enhancedGeom("M 0 0 L 100", view, pl), 1, 0, 0},
		"enhanced cut C":  {enhancedGeom("M 0 0 C 1 2", view, pl), 1, 0, 0},
		"enhanced cut Q":  {enhancedGeom("M 0 0 Q 1", view, pl), 1, 0, 0},
		"enhanced worked": {enhancedGeom("M ?f0 0", view, pl), 0, 0, 0},
		"enhanced other":  {enhancedGeom("U 1 2 3 4 5 6", view, pl), 0, 0, 0},
		"enhanced blind":  {enhancedGeom("M 0 0", "", pl), 0, 0, 0},
		"svg absolute":    {svgGeom("M0 0 L10 0 H20 V10 C1 2 3 4 5 6 S7 8 9 10 Q1 2 3 4 T5 6 A1 1 0 0 1 9 9 Z", view, pl), 1, 4, 4},
		"svg relative":    {svgGeom("m0 0 10 0 h5 v5 l1 1 c1 2 3 4 5 6 s1 2 3 4 q1 2 3 4 t1 1 a1 1 0 0 1 2 2 z", view, pl), 1, 5, 4},
		"svg smooth":      {svgGeom("M0 0 s10 10 20 0", view, pl), 1, 0, 1},
		"svg flat":        {svgGeom("M0 0 L10 0", view, pl), 1, 1, 0},
		"svg short":       {svgGeom("M0 0 L1", view, pl), 1, 0, 0},
		"svg only letter": {svgGeom("x", view, pl), 0, 0, 0},
		"rect":            {presetPath("rect", pl), 1, 3, 0},
		"hexagon":         {presetPath("hexagon", pl), 1, 5, 0},
		"triangle":        {presetPath("triangle", pl), 1, 2, 0},
		"rtTriangle":      {presetPath("rtTriangle", pl), 1, 2, 0},
		"diamond":         {presetPath("diamond", pl), 1, 3, 0},
		"pentagon":        {presetPath("pentagon", pl), 1, 4, 0},
		"octagon":         {presetPath("octagon", pl), 1, 7, 0},
		"ellipse":         {presetPath("ellipse", pl), 1, 0, 4},
		"unknown":         {presetPath("cloud", pl), 0, 0, 0},
		"rounded":         {rectPath(pl, 100), 1, 4, 4},
		"not rounded":     {rectPath(pl, 0), 1, 3, 0},
	} {
		moves, lines, curves := strings.Count(c.got, "<a:moveTo>"), strings.Count(c.got, "<a:lnTo>"), strings.Count(c.got, "<a:cubicBezTo>")+strings.Count(c.got, "<a:quadBezTo>")
		if moves != c.moves || lines != c.lines || curves != c.curves {
			t.Errorf("%s: %d moves, %d lines, %d curves, want %d, %d, %d: %s", name, moves, lines, curves, c.moves, c.lines, c.curves, c.got)
		}
	}
}
