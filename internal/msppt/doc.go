// Package msppt reads the presentations of PowerPoint 97 to 2003 (.ppt) and
// writes them as .pptx, following Microsoft's published [MS-PPT] and [MS-ODRAW]
// descriptions.
//
// It keeps the slides in their order, the size of a slide, which slides are
// hidden; the text of every shape with its looks resolved, from the master's
// text styles where the slide says nothing; drawn shapes with their fills,
// lines, arrows, dashes and freeform paths; pictures, also as the background of
// a slide or a master; the date, the footer and the slide number; and
// the preview picture of an embedded chart or equation.
//
// It leaves out decryption, animation, sound, video, comments, notes, document
// properties, the data of embedded objects, hyperlinks and diagnostics. A table
// stays what it is in the file: boxes and lines.
//
// Translated from github.com/HuiTurn/ppt2pptx (MIT), whose licence is in
// LICENSE-ppt2pptx.
package msppt

import (
	"errors"
	"fmt"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// ErrPassword is returned for a file that needs a password.
var ErrPassword = errors.New("msppt: the file has a password")

const (
	maxText   = 8 << 20   // a crafted file can name the same text many times
	maxOutput = 256 << 20 // the whole .pptx
)

// ToPptx converts a .ppt file.
func ToPptx(file []byte) (pptx []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			pptx, err = nil, fmt.Errorf("%w: %v", cfb.ErrBroken, r)
		}
	}()
	parts, err := cfb.Streams(file)
	if err != nil {
		return nil, err
	}
	p := &ppt{stream: parts["powerpoint document"], pictures: parts["pictures"], user: parts["current user"],
		props: map[int]int{}, masters: map[int][]masterStyle{}, images: map[int]image{}}
	if err := p.read(); err != nil {
		return nil, err
	}
	return p.write()
}

// spend bounds the work on a crafted file, where a few bytes can ask for the same
// thing millions of times.
func (p *ppt) spend(n int) {
	if p.work += n; p.work > 1<<27 {
		panic("too much work")
	}
}
