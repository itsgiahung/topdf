package msppt

import (
	"github.com/itsgiahung/topdf/internal/cfb"
	"github.com/itsgiahung/topdf/internal/odraw"
)

// picture is a picture on a slide, cropped to part of itself.
type picture struct {
	box
	image        image
	crop         [4]int // left, top, right, bottom
	rotation     int
	flipH, flipV bool
	transparent  string
	line, dash   string
	lineWidth    num
}

// background is what a slide or a master paints under its objects.
type background struct {
	color, end string
	angle      int
	gradient   int
	image      *image
}

// readPictures takes the pictures out of the store, by the number the shapes give
// them.
func (p *ppt) readPictures() {
	index := 0
	p.walk(p.document.body, 0, func(r record) {
		if r.typ != rtBse {
			return
		}
		index++
		data, kind := odraw.Stored(odraw.Record{Kind: r.typ, Instance: r.inst, Body: r.body}, p.pictures)
		if data == nil || kind == "" {
			return
		}
		p.spend(len(data) / 2)
		p.images[index] = image{data, kind}
	})
}

// shapePictures reads the pictures of a slide or master.
func (p *ppt) shapePictures(r record) []picture {
	var out []picture
	p.shapes(r, nil, func(shape record, space *groupSpace) {
		children := split(shape.body)
		fopt, ok := child(children, rtFopt)
		if !ok {
			return
		}
		properties := foptProperties(fopt)
		pictureOf, ok := p.images[properties[260]]
		if !ok {
			return
		}
		place := p.anchor(children, len(out), space, 1)
		crop := func(id int) int { return mul(float64(int32(properties[id])) / 65536 * 100000) }
		turn, flipH, flipV := p.transform(children, properties)
		rotation, flipH, flipV := combineTransform(turn, flipH, flipV, space)
		one := picture{box: place, image: pictureOf, rotation: rotation, flipH: flipH, flipV: flipV,
			transparent: p.officeColor(num{properties[263], hasKey(properties, 263)}),
			lineWidth:   p.lineWidth(properties, space),
			crop:        [4]int{crop(258), crop(256), crop(259), crop(257)}}
		if hasLine(properties) {
			if one.line = p.officeColor(num{properties[448], hasKey(properties, 448)}); one.line == "" {
				one.line = "000000"
			}
			one.dash = lineDash(properties)
		}
		out = append(out, one)
	})
	return out
}

// backgroundOf reads what a slide or master paints under its objects.
func (p *ppt) backgroundOf(r record) background {
	var found background
	p.walk(r.body, 0, func(shape record) {
		if found.color != "" || found.image != nil || shape.typ != rtSp {
			return
		}
		children := split(shape.body)
		sp, ok := child(children, rtSpShape)
		if !ok || len(sp.body) < 8 || cfb.U32(sp.body, 4)&0x400 == 0 {
			return
		}
		fopt, ok := child(children, rtFopt)
		if !ok {
			return
		}
		properties := foptProperties(fopt)
		fillType := properties[384]
		if fillType == 3 {
			if pictureOf, ok := p.images[properties[390]]; ok {
				found = background{image: &pictureOf}
			}
			return
		}
		color := p.officeColor(num{properties[385], hasKey(properties, 385)})
		if color == "" {
			return
		}
		back := p.officeColor(num{properties[387], hasKey(properties, 387)})
		// A fill type of four and more is a gradient, painted from the second
		// colour to the first.
		if fillType >= 4 && back != "" {
			found = background{color: back, end: color, angle: gradientAngle(properties), gradient: fillType}
			if int32(properties[395]) < 0 { // a negative angle runs from the fill colour
				found.color, found.end = color, back
			}
			return
		}
		found = background{color: color}
	})
	return found
}
