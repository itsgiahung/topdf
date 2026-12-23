package msppt

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// The record types of [MS-ODRAW] that are read here, by number.
const (
	rtSpgr         = 0xF003
	rtSp           = 0xF004
	rtFspgr        = 0xF009
	rtSpShape      = 0xF00A
	rtTertiaryFopt = 0xF122
	rtFopt         = 0xF00B
	rtClientText   = 0xF00D
	rtChildAnch    = 0xF00F
	rtClientAnch   = 0xF010
	rtClientData   = 0xF011
	rtBse          = 0xF007
)

// box is where a shape is: its left and top edge, and its size.
type box struct{ left, top, width, height int }

// matrix is an affine transformation: x' = a·x + c·y + tx, y' = b·x + d·y + ty.
type matrix struct{ a, b, c, d, tx, ty float64 }

// groupSpace is the coordinate space a group gives its children.
type groupSpace struct {
	coordLeft, coordTop, coordRight, coordBottom int
	absLeft, absTop, absRight, absBottom         int
	m                                            matrix
	known                                        bool // m holds the space's own matrix
	flipH, flipV                                 bool
	grow                                         func(int) int // moves the rows of a table, nil for none
}

// child gives the first of some records of a type.
func child(list []record, typ int) (record, bool) {
	for _, r := range list {
		if r.typ == typ {
			return r, true
		}
	}
	return record{}, false
}

// clientRect reads the rectangle of a shape inside its group, in the units of
// the group.
func clientRect(body []byte) ([4]int, bool) {
	if len(body) < 8 {
		return [4]int{}, false
	}
	return [4]int{cfb.I16(body, 2), cfb.I16(body, 0), cfb.I16(body, 4), cfb.I16(body, 6)}, true
}

// childRect reads the rectangle of a shape inside its group, in the units of
// drawings.
func childRect(body []byte) ([4]int, bool) {
	if len(body) < 16 {
		return [4]int{}, false
	}
	return [4]int{cfb.I32(body, 0), cfb.I32(body, 4), cfb.I32(body, 8), cfb.I32(body, 12)}, true
}

func rectToBox(rect [4]int, minimum int) box {
	return box{rect[0], rect[1], max(minimum, rect[2]-rect[0]), max(minimum, rect[3]-rect[1])}
}

func (s *groupSpace) matrix() matrix {
	if s.known {
		return s.m
	}
	width := max(1, s.coordRight-s.coordLeft)
	height := max(1, s.coordBottom-s.coordTop)
	scaleX := float64(s.absRight-s.absLeft) / float64(width)
	scaleY := float64(s.absBottom-s.absTop) / float64(height)
	return matrix{scaleX, 0, 0, scaleY,
		float64(s.absLeft) - scaleX*float64(s.coordLeft),
		float64(s.absTop) - scaleY*float64(s.coordTop)}
}

func compose(parent, child matrix) matrix {
	return matrix{
		parent.a*child.a + parent.c*child.b, parent.b*child.a + parent.d*child.b,
		parent.a*child.c + parent.c*child.d, parent.b*child.c + parent.d*child.d,
		parent.a*child.tx + parent.c*child.ty + parent.tx,
		parent.b*child.tx + parent.d*child.ty + parent.ty,
	}
}

func mul(v float64) int { return int(math.Round(v)) }

// transformBox maps a rectangle through a matrix, keeping the size of the result
// as the matrix scales it.
func transformBox(rect [4]int, m matrix, minimum int) box {
	centerX, centerY := float64(rect[0]+rect[2])/2, float64(rect[1]+rect[3])/2
	mappedX, mappedY := m.a*centerX+m.c*centerY+m.tx, m.b*centerX+m.d*centerY+m.ty
	width := max(minimum, mul(math.Hypot(m.a, m.b)*math.Abs(float64(rect[2]-rect[0]))))
	height := max(minimum, mul(math.Hypot(m.c, m.d)*math.Abs(float64(rect[3]-rect[1]))))
	return box{mul(mappedX - float64(width)/2), mul(mappedY - float64(height)/2), width, height}
}

// transformBoxInSpace maps a rectangle through the space of a group. A rotated
// group can scale one axis far more than the other; PowerPoint resolves that with
// the scale that keeps the area, around the middle of the group.
func transformBoxInSpace(rect [4]int, s *groupSpace, minimum int) box {
	m := s.matrix()
	scaleX, scaleY := math.Hypot(m.a, m.b), math.Hypot(m.c, m.d)
	smaller := math.Min(scaleX, scaleY)
	if smaller > 0 && math.Max(scaleX, scaleY)/smaller > 4 && (math.Abs(m.b) > 1e-12 || math.Abs(m.c) > 1e-12) {
		coordX := float64(s.coordLeft+s.coordRight) / 2
		coordY := float64(s.coordTop+s.coordBottom) / 2
		absX, absY := m.a*coordX+m.c*coordY+m.tx, m.b*coordX+m.d*coordY+m.ty
		rectX, rectY := float64(rect[0]+rect[2])/2, float64(rect[1]+rect[3])/2
		scale := math.Sqrt(math.Abs(m.a*m.d - m.b*m.c))
		angle := math.Atan2(m.b, m.a)
		deltaX, deltaY := (rectX-coordX)*scale, (rectY-coordY)*scale
		mappedX := absX + math.Cos(angle)*deltaX - math.Sin(angle)*deltaY
		mappedY := absY + math.Sin(angle)*deltaX + math.Cos(angle)*deltaY
		width := max(minimum, mul(math.Abs(float64(rect[2]-rect[0]))*scale))
		height := max(minimum, mul(math.Abs(float64(rect[3]-rect[1]))*scale))
		return box{mul(mappedX - float64(width)/2), mul(mappedY - float64(height)/2), width, height}
	}
	return transformBox(rect, m, minimum)
}

// anchor gives where a shape is on its slide.
func (p *ppt) anchor(children []record, fallback int, space *groupSpace, minimum int) box {
	if r, ok := child(children, rtClientAnch); ok {
		if rect, ok := clientRect(r.body); ok {
			return rectToBox(rect, minimum)
		}
	}
	if r, ok := child(children, rtChildAnch); ok {
		if rect, ok := childRect(r.body); ok {
			if space != nil {
				b := transformBoxInSpace(rect, space, minimum)
				if space.grow != nil {
					top := space.grow(b.top)
					b.top, b.height = top, max(minimum, space.grow(b.top+b.height)-top)
				}
				return b
			}
			if max(abs(rect[0]), abs(rect[1]), abs(rect[2]), abs(rect[3])) > 100_000 {
				for i := range rect {
					rect[i] = mul(float64(rect[i]) * 576 / 914400)
				}
			}
			return rectToBox(rect, minimum)
		}
	}
	return box{288, 288 + fallback*576, 5184, 432}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// groupSpaceOf works out the space a group gives its children.
func (p *ppt) groupSpaceOf(group record, parent *groupSpace) *groupSpace {
	children := split(group.body)
	fspgr, ok := child(children, rtFspgr)
	if !ok || len(fspgr.body) < 16 {
		return parent
	}
	coord := [4]int{cfb.I32(fspgr.body, 0), cfb.I32(fspgr.body, 4), cfb.I32(fspgr.body, 8), cfb.I32(fspgr.body, 12)}
	if coord[2] <= coord[0] || coord[3] <= coord[1] {
		return parent
	}
	if max(abs(coord[0]), abs(coord[1]), abs(coord[2]), abs(coord[3])) > 10_000_000 {
		return parent
	}
	client, hasClient := child(children, rtClientAnch)
	anchored, hasChild := child(children, rtChildAnch)
	var actual [4]int
	sized := false
	switch {
	case hasClient:
		actual, sized = clientRect(client.body)
	case hasChild:
		actual, sized = childRect(anchored.body)
	}
	if !sized {
		return parent
	}
	if parent == nil && hasChild && max(abs(actual[0]), abs(actual[1]), abs(actual[2]), abs(actual[3])) > 100_000 {
		for i := range actual {
			actual[i] = mul(float64(actual[i]) * 576 / 914400)
		}
	}
	return p.groupSpace(children, parent, coord, actual)
}

// groupSpace finishes a space from the rectangles of a group.
func (p *ppt) groupSpace(children []record, parent *groupSpace, coord, actual [4]int) *groupSpace {
	scaleX := float64(actual[2]-actual[0]) / float64(coord[2]-coord[0])
	scaleY := float64(actual[3]-actual[1]) / float64(coord[3]-coord[1])
	properties := map[int]int{}
	if fopt, ok := child(children, rtFopt); ok {
		properties = foptProperties(fopt)
	}
	rotation, flipH, flipV := p.transform(children, properties)
	baseA, baseTx := scaleX, float64(actual[0])-scaleX*float64(coord[0])
	if flipH {
		baseA, baseTx = -scaleX, float64(actual[2])+scaleX*float64(coord[0])
	}
	baseD, baseTy := scaleY, float64(actual[1])-scaleY*float64(coord[1])
	if flipV {
		baseD, baseTy = -scaleY, float64(actual[3])+scaleY*float64(coord[1])
	}
	angle := float64(rotation) / 60000 * math.Pi / 180
	cosine, sine := math.Cos(angle), math.Sin(angle)
	centerX, centerY := float64(actual[0]+actual[2])/2, float64(actual[1]+actual[3])/2
	own := matrix{
		a: cosine * baseA, b: sine * baseA, c: -sine * baseD, d: cosine * baseD,
		tx: cosine*(baseTx-centerX) - sine*(baseTy-centerY) + centerX,
		ty: sine*(baseTx-centerX) + cosine*(baseTy-centerY) + centerY,
	}
	m := own
	if parent != nil {
		m = compose(parent.matrix(), own)
	}
	place := transformBox(coord, m, 1)
	s := &groupSpace{coordLeft: coord[0], coordTop: coord[1], coordRight: coord[2], coordBottom: coord[3],
		absLeft: place.left, absTop: place.top, absRight: place.left + place.width, absBottom: place.top + place.height,
		m: m, known: true, flipH: flipH, flipV: flipV}
	if parent != nil {
		s.flipH, s.flipV = parent.flipH != flipH, parent.flipV != flipV
	}
	return s
}

// shapes visits every shape of a slide or master with the space of its group.
func (p *ppt) shapes(r record, space *groupSpace, visit func(record, *groupSpace)) {
	p.spend(len(r.body) / 64)
	if p.depth > 64 { // groups in groups
		return
	}
	p.depth++
	defer func() { p.depth-- }()
	switch {
	case r.typ == rtSpgr && r.ver == containerVersion:
		children := split(r.body)
		if len(children) == 0 {
			return
		}
		nested := p.groupSpaceOf(children[0], space)
		if nested != space && isTable(children[0]) {
			nested.grow = p.rowGrowth(children[1:], nested)
		}
		for _, c := range children[1:] {
			p.shapes(c, nested, visit)
		}
	case r.typ == rtSp:
		visit(r, space)
	case r.ver == containerVersion && !roundTrip(r.typ):
		for _, c := range split(r.body) {
			p.shapes(c, space, visit)
		}
	}
}

// isTable tells whether the shape that stands for a group says it is a table.
func isTable(group record) bool {
	options, ok := child(split(group.body), rtTertiaryFopt)
	return ok && foptProperties(options)[927]&1 != 0
}

// rowGrowth gives how the rows of a table move down so that each is as high as
// its text: PowerPoint grows them as it opens a file, and a file may keep the
// heights they were given. nil when every row is high enough.
func (p *ppt) rowGrowth(shapes []record, space *groupSpace) func(int) int {
	type cell struct{ top, bottom, need int }
	var cells []cell
	var edges []int
	for _, shape := range shapes {
		if shape.typ != rtSp || len(cells) >= 4096 {
			continue
		}
		children := split(shape.body)
		textbox, ok := child(children, rtClientText)
		if !ok {
			continue
		}
		contents := p.textContents(p.descendants(textbox.body), 4)
		if len(contents) == 0 {
			continue
		}
		properties := map[int]int{}
		if fopt, ok := child(children, rtFopt); ok {
			properties = foptProperties(fopt)
		}
		place := p.anchor(children, 0, space, 1)
		need := wrappedHeight(&contents[0], place.width, insetsOf(properties)) + spaceBefore(&contents[0])
		cells = append(cells, cell{place.top, place.top + place.height, need})
		edges = append(edges, place.top, place.top+place.height)
	}
	edges = sortedUnique(edges)
	if len(edges) < 2 || len(edges) > 1024 {
		return nil
	}
	heights := make([]int, len(edges)-1)
	for i := range heights {
		heights[i] = edges[i+1] - edges[i]
	}
	// Cells of few rows first, so that a merged cell only adds what they left.
	slices.SortStableFunc(cells, func(a, b cell) int { return (a.bottom - a.top) - (b.bottom - b.top) })
	p.spend(len(cells) * len(edges) / 8)
	grown := false
	for _, c := range cells {
		from, _ := slices.BinarySearch(edges, c.top)
		to, _ := slices.BinarySearch(edges, c.bottom)
		have := 0
		for _, h := range heights[from:to] {
			have += h
		}
		if to > from && c.need > have {
			heights[to-1] += c.need - have
			grown = true
		}
	}
	if !grown {
		return nil
	}
	moved := []int{edges[0]}
	for _, h := range heights {
		moved = append(moved, moved[len(moved)-1]+h)
	}
	return func(y int) int {
		i, found := slices.BinarySearch(edges, y)
		switch {
		case found:
			return moved[i]
		case i == 0:
			return y
		case i == len(edges):
			return y + moved[i-1] - edges[i-1]
		}
		return moved[i-1] + (y-edges[i-1])*(moved[i]-moved[i-1])/(edges[i]-edges[i-1])
	}
}

// spaceBefore is the height the paragraphs of a text leave above themselves: a
// negative number is in the units of drawings, a positive one in percent of a
// line.
func spaceBefore(content *textContent) int {
	size := 18
	if len(content.runs) > 0 && content.runs[0].size > 0 {
		size = content.runs[0].size
	}
	total := 0
	for _, before := range content.befores {
		if before.v < 0 {
			total += min(-before.v, 100000)
		} else {
			total += min(before.v, 1000) * size * 8 * 12 / 1000
		}
	}
	return total
}

// foptProperties reads the numbers an OfficeArt property table gives.
func foptProperties(r record) map[int]int {
	count := min(r.inst, len(r.body)/6)
	properties := make(map[int]int, count)
	for i := range count {
		properties[cfb.U16(r.body, i*6)&0x3FFF] = cfb.U32(r.body, i*6+2)
	}
	return properties
}

func hasFill(properties map[int]int) bool {
	if flags, ok := properties[447]; ok {
		return flags&0x10 != 0
	}
	_, ok := properties[385]
	return ok
}

func hasLine(properties map[int]int) bool {
	if flags, ok := properties[511]; ok {
		return flags&0x8 != 0
	}
	_, ok := properties[448]
	return ok
}

var dashes = map[int]string{1: "sysDash", 2: "sysDot", 3: "sysDashDot", 4: "sysDashDotDot",
	5: "dot", 6: "dash", 7: "lgDash", 8: "dashDot", 9: "lgDashDot", 10: "lgDashDotDot"}

func lineDash(properties map[int]int) string { return dashes[properties[462]] }

// lineEnd reads an arrow at one end of a line: its kind and two sizes.
func lineEnd(properties map[int]int, kindAt, widthAt, lengthAt int) *[3]string {
	kind := map[int]string{1: "triangle", 2: "stealth", 3: "diamond", 4: "oval", 5: "arrow"}[properties[kindAt]]
	if kind == "" {
		return nil
	}
	sizes := map[int]string{0: "sm", 1: "med", 2: "lg"}
	return &[3]string{kind, sizes[properties[widthAt]], sizes[properties[lengthAt]]}
}

func (p *ppt) lineWidth(properties map[int]int, space *groupSpace) num {
	width, ok := properties[459]
	if !ok {
		return num{}
	}
	if space != nil {
		m := space.matrix()
		width = mul(float64(width) * math.Sqrt(math.Abs(m.a*m.d-m.b*m.c)))
	}
	return some(max(0, width))
}

// shapeStyle reads what fills a shape and what outlines it.
func (p *ppt) shapeStyle(properties map[int]int, complex map[int][]byte) (fill, line, dash, pattern, back, paint string) {
	if hasFill(properties) {
		fill = p.officeColor(num{properties[385], hasKey(properties, 385)})
	}
	back = p.officeColor(num{properties[387], hasKey(properties, 387)})
	if fill != "" && back != "" && properties[384] == 1 {
		pattern = legacyPattern(complex)
		if pattern == "" {
			pattern = "dkUpDiag"
		}
	}
	if hasFill(properties) && pattern == "" {
		paint = p.gradientOrGlass(properties, fill, back)
	}
	if hasLine(properties) {
		line = p.officeColor(num{properties[448], hasKey(properties, 448)})
	}
	if line != "" {
		dash = lineDash(properties)
	}
	if pattern == "" {
		back = ""
	}
	return fill, line, dash, pattern, back, paint
}

// gradientOrGlass writes a fill that one flat colour cannot say: a shade from one
// colour to the other, or a colour that is seen through. "" for anything else.
func (p *ppt) gradientOrGlass(properties map[int]int, fill, back string) string {
	if fill == "" {
		if hasKey(properties, 385) {
			return ""
		}
		fill = "FFFFFF"
	}
	if back == "" {
		back = "FFFFFF"
	}
	colour := func(rgb string, opacityAt int) string {
		alpha := ""
		if v, ok := properties[opacityAt]; ok && v >= 0 && v < 0x10000 {
			alpha = fmt.Sprintf(`<a:alpha val="%d"/>`, mul(float64(v)*100000/65536))
		}
		return `<a:srgbClr val="` + rgb + `">` + alpha + `</a:srgbClr>`
	}
	kind := properties[384]
	if kind < 4 || kind > 7 {
		if v, ok := properties[386]; kind == 0 && ok && v >= 0 && v < 0x10000 {
			return `<a:solidFill>` + colour(fill, 386) + `</a:solidFill>`
		}
		return ""
	}
	// The stops go from the start of DrawingML: the far end of a line, or the
	// middle of a path.
	first, last := colour(back, 388), colour(fill, 386)
	focus := int(int32(properties[396]))
	// A negative angle runs from the fill colour, and a focus of 100 turns the
	// shade round again.
	if (int32(properties[395]) < 0 && kind != 5 && kind != 6) != (focus == 100 || focus == -100) {
		first, last = last, first
	}
	stop := func(at int, c string) string { return fmt.Sprintf(`<a:gs pos="%d">%s</a:gs>`, at*1000, c) }
	stops := stop(0, first) + stop(100, last)
	if focus > -100 && focus < 100 && focus != 0 {
		outer, inner := colour(fill, 386), colour(back, 388)
		if focus < 0 {
			outer, inner = inner, outer
		}
		stops = stop(0, outer) + stop(100-abs(focus), inner) + stop(100, outer)
	}
	shade := fmt.Sprintf(`<a:lin ang="%d" scaled="1"/>`, gradientAngle(properties))
	if kind == 5 || kind == 6 {
		path := map[int]string{5: "rect", 6: "shape"}[kind]
		side := func(id int, far bool) int {
			v := min(max(int(int32(properties[id])), 0), 0x10000)
			if far {
				v = 0x10000 - v
			}
			return mul(float64(v) * 100000 / 65536)
		}
		shade = fmt.Sprintf(`<a:path path="%s"><a:fillToRect l="%d" t="%d" r="%d" b="%d"/></a:path>`, path,
			side(397, false), side(398, false), side(399, true), side(400, true))
	}
	return `<a:gradFill rotWithShape="1"><a:gsLst>` + stops + `</a:gsLst>` + shade + `</a:gradFill>`
}

func hasKey(m map[int]int, k int) bool {
	_, ok := m[k]
	return ok
}

var fillPatterns = map[string]string{
	"5%": "pct5", "10%": "pct10", "20%": "pct20", "25%": "pct25", "30%": "pct30",
	"40%": "pct40", "50%": "pct50", "60%": "pct60", "70%": "pct70", "75%": "pct75",
	"80%": "pct80", "90%": "pct90",
	"light downward diagonal": "ltDnDiag", "light upward diagonal": "ltUpDiag",
	"dark downward diagonal": "dkDnDiag", "dark upward diagonal": "dkUpDiag",
	"wide downward diagonal": "wdDnDiag", "wide upward diagonal": "wdUpDiag",
	"light vertical": "ltVert", "light horizontal": "ltHorz",
	"narrow vertical": "narVert", "narrow horizontal": "narHorz",
	"dark vertical": "dkVert", "dark horizontal": "dkHorz",
	"dashed downward diagonal": "dashDnDiag", "dashed upward diagonal": "dashUpDiag",
	"dashed horizontal": "dashHorz", "dashed vertical": "dashVert",
	"small confetti": "smConfetti", "large confetti": "lgConfetti",
	"zig zag": "zigZag", "wave": "wave", "diagonal brick": "diagBrick",
	"horizontal brick": "horzBrick", "weave": "weave", "plaid": "plaid", "divot": "divot",
}

// legacyPattern reads the older name of a fill pattern.
func legacyPattern(complex map[int][]byte) string {
	raw := complex[391]
	if raw == nil {
		return ""
	}
	name, _, _ := strings.Cut(cfb.UTF16(raw), "\x00")
	return fillPatterns[strings.ToLower(strings.TrimSpace(name))]
}

// transform reads how a shape is turned and flipped.
func (p *ppt) transform(children []record, properties map[int]int) (int, bool, bool) {
	rotation := mul(float64(int32(properties[4])) / 65536 * 60000)
	var flags int
	if sp, ok := child(children, rtSpShape); ok && len(sp.body) >= 8 {
		flags = cfb.U32(sp.body, 4)
	}
	return rotation, flags&0x40 != 0, flags&0x80 != 0
}

// gradientAngle turns the counter-clockwise angle of OfficeArt into the one of
// DrawingML.
func gradientAngle(properties map[int]int) int {
	angle := math.Mod(90-float64(int32(properties[395]))/65536, 360)
	if angle < 0 {
		angle += 360
	}
	return mul(angle * 60000)
}

// adjustments gives the bend of an elbow connector, or the ends of an arc, as
// DrawingML measures them.
func adjustments(shapeType int, properties map[int]int) []int {
	switch {
	case shapeType >= 61 && shapeType <= 63 || shapeType == 106:
		// The tip of a callout: OfficeArt counts from the corner of a box of
		// 21600, DrawingML from the middle of one of 100000.
		tip := func(id, usual int) int {
			v := usual
			if p, ok := properties[id]; ok {
				v = int(int32(p))
			}
			return mul(float64(v)*100000/21600) - 50000
		}
		return []int{tip(327, 1350), tip(328, 25920)}
	case shapeType == 19:
		degrees := func(id, usual int) int {
			v := usual
			if p, ok := properties[id]; ok {
				v = int(int32(p))
			}
			return ((mul(float64(v)/65536*60000) % 21600000) + 21600000) % 21600000
		}
		return []int{degrees(327, -90<<16), degrees(328, 0)}
	case shapeType == 34 && hasKey(properties, 327):
		return []int{mul(float64(int32(properties[327])) * 100000 / 21600)}
	}
	return nil
}

// connectorTransform keeps the ends of an elbow connector where they were.
func connectorTransform(shapeType, rotation int, flipH, flipV bool) (int, bool, bool) {
	if shapeType != 34 || flipV {
		return rotation, flipH, flipV
	}
	rotation = (rotation + 10800000) % 21600000
	if !flipH {
		flipH, flipV = true, true
	}
	return rotation, flipH, flipV
}

// drawingmlTransform turns a mirrored ellipse the right way round.
func drawingmlTransform(shapeType, rotation int, flipH, flipV bool) (int, bool, bool) {
	if shapeType == 3 && flipH != flipV {
		rotation = -rotation
	}
	return rotation, flipH, flipV
}

// combineTransform adds the turn of a group to the turn of a shape in it.
func combineTransform(rotation int, flipH, flipV bool, space *groupSpace) (int, bool, bool) {
	if space == nil {
		return rotation, flipH, flipV
	}
	m := space.matrix()
	return rotation + mul(math.Atan2(m.b, m.a)*180/math.Pi*60000), flipH != space.flipH, flipV != space.flipV
}
