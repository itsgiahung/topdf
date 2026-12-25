package topdf

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// The files of testdata/features hold the same content in all ten formats, many
// features each. Every one is converted, and words from its start, middle and
// end have to come out.
func TestFeatureFiles(t *testing.T) {
	text := []string{"Thông báo về các tính năng", "Chú thích cuối trang", "Phạm vi áp dụng", "Nguyễn Thị Ngọc Ánh", "Trang ngang"}
	sheet := []string{"BẢNG LƯƠNG", "Đặng Quốc Bảo", "Tổng cộng", "Phần trăm", "Sang trang mới"}
	slides := []string{"Kế hoạch năm 2027", "Chi tiết cấp hai", "Triển khai", "Quý 3", "xoay nghiêng"}
	for name, words := range map[string][]string{
		"features.odt": text, "features.docx": text, "features.doc": text, "features.rtf": text,
		"features.ods": sheet, "features.xlsx": sheet, "features.xls": sheet,
		"features.odp": slides, "features.pptx": slides, "features.ppt": slides,
	} {
		t.Run(name, func(t *testing.T) {
			file, err := os.ReadFile(filepath.Join("testdata", "features", name))
			if err != nil {
				t.Fatal(err)
			}
			if pdf, err := Convert(context.Background(), file); err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
				t.Fatalf("%v, %.10q", err, pdf)
			}
			// The words are looked up in the documents the PDF is drawn from,
			// without the tags that split them.
			docx, err := toDocx(context.Background(), file, Options{})
			if err != nil {
				t.Fatal(err)
			}
			var all []byte
			for _, part := range docx {
				z, err := ooxml.Open(part)
				if err != nil {
					t.Fatal(err)
				}
				for _, p := range []string{"word/document.xml", "word/footnotes.xml", "word/header1.xml"} {
					data, _ := z.Part(p)
					all = append(all, plain(data)...)
				}
			}
			for _, w := range words {
				if !bytes.Contains(all, []byte(w)) {
					t.Errorf("%q is lost", w)
				}
			}
		})
	}
}

// plain drops the tags of XML.
func plain(xml []byte) []byte {
	out, inside := make([]byte, 0, len(xml)/4), false
	for _, c := range xml {
		switch {
		case c == '<':
			inside = true
		case c == '>':
			inside = false
		case !inside:
			out = append(out, c)
		}
	}
	return out
}
