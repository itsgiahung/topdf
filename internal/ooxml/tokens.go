package ooxml

import (
	"bytes"
	"encoding/xml"
	"io"
)

// maxToken bounds one tag or one stretch of text. encoding/xml keeps a whole tag
// in memory, with some 80 bytes for each two of its attributes.
const maxToken = 4 << 20

// Tokens reads the XML of a file that may come from a stranger.
type Tokens struct {
	d  *xml.Decoder
	in capped
}

type capped struct {
	*bytes.Reader
	left int
}

func (c *capped) ReadByte() (byte, error) {
	if c.left--; c.left < 0 {
		return 0, ErrTooBig
	}
	return c.Reader.ReadByte()
}

// NewTokens takes text in UTF-8, whatever its first line says.
func NewTokens(data []byte) *Tokens {
	t := &Tokens{in: capped{Reader: bytes.NewReader(data)}}
	t.d = xml.NewDecoder(&t.in)
	t.d.Strict = false
	t.d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	return t
}

// Next gives the next token and its cost in nodes of a tree. The error is io.EOF
// at the end, ErrTooBig or ErrBroken.
func (t *Tokens) Next() (xml.Token, int, error) {
	t.in.left = maxToken
	token, err := t.d.RawToken()
	switch {
	case err == io.EOF:
		return nil, 0, err
	case t.in.left < 0:
		return nil, 0, ErrTooBig
	case err != nil:
		return nil, 0, ErrBroken
	}
	if tag, ok := token.(xml.StartElement); ok {
		return token, 1 + len(tag.Attr)/8, nil
	}
	return token, 1, nil
}
