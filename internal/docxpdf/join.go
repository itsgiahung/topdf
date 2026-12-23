package docxpdf

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
)

var errJoin = errors.New("docxide: unexpected PDF")

// join puts the pages of several PDF files that docxide wrote into one. It
// reads just the form that docxide writes: one cross-reference stream, and
// object streams. The structure for screen readers is not taken along.
func join(files [][]byte) ([]byte, error) {
	if len(files) == 1 {
		return files[0], nil
	}
	out := bytes.NewBufferString("%PDF-1.7\n%\x80\x80\x80\x80\n")
	for _, file := range files {
		out.Grow(len(file)) // about as long as all of them together
	}
	at := []int{0, 0, 0} // where objects stand; 1 is the catalog, 2 the root of the pages
	add := func(n int, body []byte) {
		at[n] = out.Len()
		fmt.Fprintf(out, "%d 0 obj\n%s\nendobj\n", n, body)
	}
	var kids []byte
	pages := 0
	for _, file := range files {
		objects, err := readObjects(file)
		if err != nil {
			return nil, err
		}
		tree := 0
		for n, o := range objects {
			if bytes.Contains(o.dict, []byte("/Type /Pages\n")) {
				tree = n
			}
		}
		count := objects[tree].dict
		if i := bytes.LastIndex(count, []byte("/Count ")); tree == 0 || i < 0 {
			return nil, errJoin
		} else {
			pages += leadingInt(count[i+7:])
		}
		// Only what the pages need goes along, with new numbers from the first
		// free one on.
		names := map[int]int{tree: len(at)}
		for todo := []int{tree}; len(todo) > 0; todo = todo[1:] {
			o, ok := objects[todo[0]]
			if !ok {
				return nil, errJoin
			}
			o.dict = renumber(o.dict, func(n int) int {
				if names[n] == 0 {
					names[n] = len(names) + names[tree]
					todo = append(todo, n)
				}
				return names[n]
			})
			if todo[0] == tree {
				o.dict = append([]byte("<<\n  /Parent 2 0 R"), bytes.TrimPrefix(o.dict, []byte("<<"))...)
				kids = fmt.Appendf(kids, "%d 0 R ", names[tree])
			}
			for len(at) <= names[todo[0]] {
				at = append(at, 0)
			}
			add(names[todo[0]], append(o.dict, o.stream...))
		}
	}
	add(1, []byte("<< /Type /Catalog /Pages 2 0 R >>"))
	add(2, fmt.Appendf(nil, "<< /Type /Pages /Count %d /Kids [%s] >>", pages, kids))
	table := out.Len()
	fmt.Fprintf(out, "xref\n0 %d\n0000000000 65535 f \n", len(at))
	for _, offset := range at[1:] {
		fmt.Fprintf(out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(at), table)
	return out.Bytes(), nil
}

// object is one of a file: its dictionary, and "stream" with what follows.
type object struct{ dict, stream []byte }

func readObjects(file []byte) (map[int]object, error) {
	_, end, _ := bytes.Cut(file[max(0, len(file)-64):], []byte("startxref\n"))
	last := leadingInt(end)
	if last <= 0 || last >= len(file) {
		return nil, errJoin
	}
	rows, err := inflate(file[last:])
	if err != nil {
		return nil, err
	}
	out := map[int]object{}
	starts := []int{last}
	plain := map[int]int{} // offset → number
	for n := 0; (n+1)*7 <= len(rows); n++ {
		if row := rows[n*7:]; row[0] == 1 {
			offset := int(binary.BigEndian.Uint32(row[1:]))
			if offset >= len(file) {
				return nil, errJoin
			}
			starts = append(starts, offset)
			plain[offset] = n
		}
	}
	slices.Sort(starts)
	starts = slices.Compact(starts)
	for i, offset := range starts[:len(starts)-1] {
		raw, ok := bytes.CutPrefix(file[offset:starts[i+1]], fmt.Appendf(nil, "%d 0 obj\n", plain[offset]))
		stop := bytes.LastIndex(raw, []byte("\nendobj"))
		split := bytes.Index(raw, []byte("stream\n"))
		if !ok || stop < 0 || split < 0 || split > stop {
			return nil, errJoin
		}
		o := object{raw[:split], raw[split:stop]}
		if !bytes.Contains(o.dict, []byte("/Type /ObjStm")) {
			out[plain[offset]] = o
			continue
		}
		_, first, _ := bytes.Cut(o.dict, []byte("/First "))
		data, err := inflate(raw)
		head := leadingInt(first)
		if err != nil || head > len(data) {
			return nil, errJoin
		}
		index := bytes.Fields(data[:head])
		data = data[head:]
		for j := 0; j+1 < len(index); j += 2 {
			from, to := leadingInt(index[j+1]), len(data)
			if j+3 < len(index) {
				to = leadingInt(index[j+3])
			}
			if from > to || to > len(data) {
				return nil, errJoin
			}
			out[leadingInt(index[j])] = object{dict: bytes.TrimSpace(data[from:to])}
		}
	}
	return out, nil
}

func inflate(raw []byte) ([]byte, error) {
	_, data, _ := bytes.Cut(raw, []byte("stream\n"))
	z, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, errJoin
	}
	return io.ReadAll(io.LimitReader(z, 256<<20))
}

func leadingInt(s []byte) int {
	i := 0
	for i < len(s) && i < 10 && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	n, _ := strconv.Atoi(string(s[:i]))
	return n
}

// renumber changes every reference, such as "12 0 R", that is not in a string.
func renumber(dict []byte, name func(int) int) []byte {
	out := make([]byte, 0, len(dict)+32)
	deep := 0 // in brackets of a string
	for i := 0; i < len(dict); i++ {
		c := dict[i]
		switch {
		case deep > 0 && c == '\\' && i+1 < len(dict):
			out = append(out, c)
			i++
			c = dict[i]
		case c == '(':
			deep++
		case c == ')':
			deep--
		case deep == 0 && c >= '0' && c <= '9' && bytes.IndexByte([]byte(" [\n"), dict[max(0, i-1)]) >= 0:
			z := i
			for z < len(dict) && dict[z] >= '0' && dict[z] <= '9' {
				z++
			}
			if bytes.HasPrefix(dict[z:], []byte(" 0 R")) {
				out = strconv.AppendInt(out, int64(name(leadingInt(dict[i:z]))), 10)
			} else {
				out = append(out, dict[i:z]...)
			}
			i = z - 1
			continue
		}
		out = append(out, c)
	}
	return out
}
