// Package htmldocx writes the web pages inside a .docx (w:altChunk) as
// paragraphs and tables. Many web sites make their "Word" files that way: the
// document is empty but for one HTML or MHT part.
package htmldocx

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// ErrKind means a part of a kind that is not read. An error is better than
// paper with that part missing.
var ErrKind = errors.New("htmldocx: the document holds a part that is neither a web page nor text")

const (
	document = "word/document.xml"
	maxPage  = 32 << 20 // of HTML
	maxOut   = 96 << 20 // of the paragraphs made from it
)

var (
	chunkTag = regexp.MustCompile(`(?s)<(?:\w+:)?altChunk\b[^>]*/>|<(?:\w+:)?altChunk\b[^>]*>.*?</(?:\w+:)?altChunk\s*>`)
	chunkID  = regexp.MustCompile(`\w+:id\s*=\s*["']([^"']*)["']`)
)

// Expand gives the .docx with its web pages written out and its wrapped
// diagrams moved; the same file when it has neither.
func Expand(docx []byte) ([]byte, error) {
	f, err := ooxml.Open(docx)
	if err != nil {
		return nil, err
	}
	body, err := f.Part(document)
	if err != nil {
		return nil, err
	}
	body, moved := ownDiagrams(body)
	if !chunkTag.Match(body) {
		if !moved {
			return docx, nil
		}
		return replace(docx, body)
	}
	rels, err := f.Rels(document)
	if err != nil {
		return nil, err
	}
	room := maxOut
	body = chunkTag.ReplaceAllFunc(body, func(tag []byte) []byte {
		id := chunkID.FindSubmatch(tag)
		if err != nil || id == nil {
			return nil
		}
		var part, out []byte
		if part, err = f.Part(rels[string(id[1])].Target); err == nil && part != nil {
			out, err = convert(part, room)
			room -= len(out)
		}
		return out
	})
	if err != nil {
		return nil, err
	}
	return replace(docx, body)
}

// replace copies the .docx with another main part.
func replace(docx, body []byte) ([]byte, error) {
	from, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		return nil, ooxml.ErrBroken
	}
	var out bytes.Buffer
	to := zip.NewWriter(&out)
	for _, p := range from.File {
		if !strings.EqualFold(strings.TrimPrefix(p.Name, "/"), document) {
			err = to.Copy(p)
		} else if w, e := to.Create(document); e != nil {
			err = e
		} else {
			_, err = w.Write(body)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := to.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// convert gives the paragraphs of one part.
func convert(part []byte, room int) ([]byte, error) {
	if len(part) > maxPage || room <= 0 {
		return nil, ooxml.ErrTooBig
	}
	kind := ""
	start := bytes.TrimLeft(part[:min(len(part), 512)], "\xef\xbb\xbf \t\r\n")
	if has(start, "mime-version:") || has(start, "content-type:") {
		if part, kind = page(bytes.TrimLeft(part, "\xef\xbb\xbf \t\r\n"), 0); part == nil {
			return nil, ErrKind
		}
	} else if has(start, "PK\x03\x04") {
		return inside(part, room)
	} else if has(start, "{\\rtf") || has(start, "\xd0\xcf\x11\xe0") {
		return nil, ErrKind
	}
	r, err := charset.NewReader(bytes.NewReader(part), kind)
	if err != nil {
		return nil, ErrKind
	}
	text, err := io.ReadAll(io.LimitReader(r, 2*maxPage))
	if err != nil {
		return nil, ErrKind
	}
	if !bytes.ContainsRune(text, '<') { // plain text
		text = []byte("<pre>" + html.EscapeString(string(text)) + "</pre>")
	}
	root, err := html.Parse(bytes.NewReader(text))
	if err != nil {
		return nil, ooxml.ErrTooBig // nested too deep
	}
	w := &writer{css: map[string][]cssRule{}, items: map[*html.Node]int{}, room: &room, width: 451}
	w.rules(root)
	w.node(root, style{font: "Times New Roman", size: 12, line: 1})
	w.flush()
	if room < 0 {
		return nil, ooxml.ErrTooBig
	}
	return []byte(w.out.String()), nil
}

func has(b []byte, prefix string) bool {
	return len(b) >= len(prefix) && strings.EqualFold(string(b[:len(prefix)]), prefix)
}

// needsParts matches what points from the body of a document to its other parts.
var needsParts = regexp.MustCompile(`\br:(?:id|embed|link)=|<w:(?:numPr|footnoteReference|endnoteReference|altChunk)\b`)

// inside gives the paragraphs and tables of a .docx that is a part of another,
// when they stand on their own. Its styles are those of the outer file.
func inside(part []byte, room int) ([]byte, error) {
	f, err := ooxml.Open(part)
	if err != nil {
		return nil, ErrKind
	}
	xml, err := f.Part(document)
	if err != nil {
		return nil, err
	}
	_, body, found := bytes.Cut(xml, []byte("<w:body>"))
	end := bytes.LastIndex(body, []byte("</w:body>"))
	if !found || end < 0 || needsParts.Match(body) {
		return nil, ErrKind
	}
	body = body[:end]
	if i := bytes.LastIndex(body, []byte("<w:sectPr")); i >= 0 && bytes.LastIndex(body, []byte("</w:p>")) < i {
		body = body[:i] // the page setup is that of the outer file
	}
	if len(body) > room {
		return nil, ooxml.ErrTooBig
	}
	return body, nil
}

// page finds the web page of an MHT file, with its type.
func page(raw []byte, depth int) ([]byte, string) {
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil || depth > 3 {
		return nil, ""
	}
	return pageOf(m.Header.Get("Content-Type"), m.Header.Get("Content-Transfer-Encoding"), m.Body, depth)
}

func pageOf(kind, encoding string, body io.Reader, depth int) ([]byte, string) {
	media, params, _ := mime.ParseMediaType(kind)
	if strings.HasPrefix(media, "multipart/") && depth < 4 {
		parts := multipart.NewReader(body, params["boundary"])
		for {
			p, err := parts.NextRawPart()
			if err != nil {
				return nil, ""
			}
			if out, kind := pageOf(p.Header.Get("Content-Type"), p.Header.Get("Content-Transfer-Encoding"), p, depth+1); out != nil {
				return out, kind
			}
		}
	}
	if media != "text/html" && media != "application/xhtml+xml" {
		return nil, ""
	}
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, body)
	case "quoted-printable":
		raw, _ := io.ReadAll(body)
		body = bytes.NewReader(unquote(raw))
	}
	out, _ := io.ReadAll(body) // what can be read of a damaged one
	return append([]byte{}, out...), kind
}

// unquote undoes quoted-printable. The one of the standard library stops at the
// bare = that these files often have.
func unquote(in []byte) []byte {
	out := make([]byte, 0, len(in))
	for i := 0; i < len(in); i++ {
		if in[i] != '=' {
			out = append(out, in[i])
			continue
		}
		rest := in[i+1:]
		switch {
		case bytes.HasPrefix(rest, []byte("\r\n")):
			i += 2
		case bytes.HasPrefix(rest, []byte("\n")):
			i++
		case len(rest) > 1 && digit(rest[0]) >= 0 && digit(rest[1]) >= 0:
			out = append(out, byte(digit(rest[0])<<4|digit(rest[1])))
			i += 2
		default:
			out = append(out, '=')
		}
	}
	return out
}

func digit(c byte) int {
	return strings.IndexByte("0123456789abcdef", bytes.ToLower([]byte{c})[0])
}
