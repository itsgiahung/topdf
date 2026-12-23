package htmldocx

import (
	"bytes"
	"regexp"
)

var (
	runStart  = regexp.MustCompile(`<w:r[ >]`)
	paraStart = regexp.MustCompile(`<w:p[ >]`)
	words     = regexp.MustCompile(`<w:t[ >]`)
)

// ownDiagrams gives each SmartArt that text wraps around a paragraph of its
// own, ahead of the one that holds it: the engine draws such a paragraph as the
// diagram alone and drops its words.
func ownDiagrams(body []byte) ([]byte, bool) {
	var out []byte
	done := 0
	for from := 0; ; {
		i := bytes.Index(body[from:], []byte("<wp:anchor"))
		if i < 0 {
			break
		}
		at := from + i
		j := bytes.Index(body[at:], []byte("</wp:anchor>"))
		if j < 0 {
			break
		}
		from = at + j
		anchor := body[at:from]
		if !bytes.Contains(anchor, []byte("/drawingml/2006/diagram")) || bytes.Contains(anchor, []byte("<wp:wrapNone")) {
			continue
		}
		p, r := last(paraStart, body[:at]), last(runStart, body[:at])
		rEnd := bytes.Index(body[from:], []byte("</w:r>"))
		if p < done || r < p || rEnd < 0 {
			continue
		}
		rEnd += from + len("</w:r>")
		pEnd := bytes.Index(body[rEnd:], []byte("</w:p>"))
		if pEnd < 0 || !words.Match(body[p:r]) && !words.Match(body[rEnd:rEnd+pEnd]) {
			continue
		}
		out = append(out, body[done:p]...)
		out = append(append(append(out, "<w:p>"...), body[r:rEnd]...), "</w:p>"...)
		out = append(append(out, body[p:r]...), body[rEnd:rEnd+pEnd]...)
		done, from = rEnd+pEnd, rEnd
	}
	if done == 0 {
		return body, false
	}
	return append(out, body[done:]...), true
}

// last gives where the pattern is found last, or -1.
func last(re *regexp.Regexp, b []byte) int {
	for end := len(b); ; {
		i := bytes.LastIndexByte(b[:end], '<')
		if i < 0 {
			return -1
		}
		if loc := re.FindIndex(b[i:min(len(b), i+8)]); loc != nil && loc[0] == 0 {
			return i
		}
		end = i
	}
}
