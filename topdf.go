// Package topdf turns Word, Excel and PowerPoint files into PDF, old formats
// (.doc, .xls, .ppt), .rtf and OpenDocument (.odt, .ods, .odp) included. It
// needs no Office, no LibreOffice and no cgo, and works the same on Linux,
// Windows, macOS and Android.
//
// Files may come from strangers: nothing outside the file is ever opened, and
// time and memory are bounded. Most conversions take about 100 MB, but the layout
// engine alone may take up to 512, so a server should limit how many run at once.
//
// The first conversion of a process takes a second longer than the others.
package topdf

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/itsgiahung/topdf/internal/cfb"
	"github.com/itsgiahung/topdf/internal/docxpdf"
	"github.com/itsgiahung/topdf/internal/htmldocx"
	"github.com/itsgiahung/topdf/internal/msdoc"
	"github.com/itsgiahung/topdf/internal/msppt"
	"github.com/itsgiahung/topdf/internal/msxls"
	"github.com/itsgiahung/topdf/internal/odppptx"
	"github.com/itsgiahung/topdf/internal/odsxlsx"
	"github.com/itsgiahung/topdf/internal/odtdocx"
	"github.com/itsgiahung/topdf/internal/ooxml"
	"github.com/itsgiahung/topdf/internal/pptxdocx"
	"github.com/itsgiahung/topdf/internal/rtfdocx"
	"github.com/itsgiahung/topdf/internal/xlsxdocx"
)

var (
	// ErrPassword means the file can only be opened with a password.
	ErrPassword = errors.New("topdf: the file has a password")
	// ErrUnsupported means the file is none of the kinds above.
	ErrUnsupported = errors.New("topdf: not a Word, Excel, PowerPoint, RTF or OpenDocument file")
)

// Convert gives the PDF of a file. The kind is found from the content, so a
// wrong ending of the name does no harm. Any error besides ErrPassword,
// ErrUnsupported and that of ctx means a damaged file or one that is too big.
func Convert(ctx context.Context, file []byte) ([]byte, error) {
	return Options{}.Convert(ctx, file)
}

// Paper is a size of paper.
type Paper int

const (
	A4     Paper = iota // the default
	Letter              // usual in North America
)

// Options are choices that Office leaves to the computer it runs on.
type Options struct {
	// Paper is for sheets that do not name a size themselves. Every other
	// page keeps the size that the file gives it.
	Paper Paper
	// SkipBlank leaves out the pages of a sheet that have nothing on them.
	// Excel prints those that stand before one that has.
	SkipBlank bool
	// MissingFont, if set, is told each font that the file asks for and the
	// computer lacks, when no stand-in has the same letter widths: lines may
	// then break elsewhere than in Office. It is called before Convert returns.
	MissingFont func(name string)
}

// Convert is like the function Convert, with these options.
func (o Options) Convert(ctx context.Context, file []byte) ([]byte, error) {
	docx, err := toDocx(ctx, file, o)
	if err != nil {
		return nil, wrap(err)
	}
	missing := o.MissingFont
	if missing == nil {
		missing = func(string) {}
	}
	pdf, err := docxpdf.Report(ctx, missing, docx...)
	if err != nil {
		return nil, wrap(err)
	}
	return pdf, nil
}

func wrap(err error) error {
	for _, password := range []error{ooxml.ErrPassword, msdoc.ErrPassword, msxls.ErrPassword, msppt.ErrPassword, odtdocx.ErrPassword, odsxlsx.ErrPassword, odppptx.ErrPassword, pptxdocx.ErrPassword, xlsxdocx.ErrPassword} {
		if errors.Is(err, password) {
			return ErrPassword
		}
	}
	if errors.Is(err, ErrPassword) || errors.Is(err, ErrUnsupported) {
		return err
	}
	return fmt.Errorf("topdf: %w", err)
}

// OldVietnamese tells whether the text was typed in the fonts from before
// Unicode (.VnTime, VNI-Times). Convert reads it without them, Office and
// LibreOffice do not. The name alone says little: many templates still have it.
func OldVietnamese(ctx context.Context, file []byte) bool {
	if !namesOldFont(file) { // most files, and reading one takes a while
		return false
	}
	docx, err := toDocx(ctx, file, Options{})
	if err != nil {
		return false
	}
	named, old, unicode := false, 0, 0
	for _, part := range docx {
		z, err := ooxml.Open(part)
		if err != nil {
			return false
		}
		for _, name := range []string{"word/styles.xml", "word/document.xml"} {
			text, _ := z.Part(name)
			named = named || bytes.Contains(text, []byte(`".Vn`)) || bytes.Contains(text, []byte(`"VNI-`))
			for _, r := range string(text) {
				switch {
				case r >= 0xA1 && r <= 0xFF:
					old++
				case r >= 0x1EA0 && r <= 0x1EF9, strings.ContainsRune("ăĂđĐơƠưƯ", r):
					unicode++
				}
			}
		}
	}
	return named && old > 3*unicode
}

// namesOldFont looks for the name of such a font anywhere in a file.
func namesOldFont(file []byte) bool {
	names := [][]byte{[]byte(".Vn"), []byte("VNI-"), []byte(".\x00V\x00n\x00"), []byte("V\x00N\x00I\x00-\x00")}
	has := func(b []byte) bool {
		return slices.ContainsFunc(names, func(name []byte) bool { return bytes.Contains(b, name) })
	}
	z, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		return has(file)
	}
	budget := int64(64 << 20)
	for _, f := range z.File {
		if !strings.HasSuffix(f.Name, ".xml") {
			continue
		}
		r, err := f.Open()
		if err != nil {
			continue
		}
		text, _ := io.ReadAll(io.LimitReader(r, budget))
		r.Close()
		if budget -= int64(len(text)); has(text) {
			return true
		}
	}
	return false
}

// toDocx gives more than one document for a big workbook.
func toDocx(ctx context.Context, file []byte, o Options) (docx [][]byte, err error) {
	defer func() {
		if r := recover(); r != nil { // a damaged file must not stop the station
			docx, err = nil, fmt.Errorf("damaged file: %v", r)
		}
	}()
	out := file
	next := func(convert func([]byte) ([]byte, error)) {
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			out, err = convert(out)
		}
	}
	sheets := func() {
		if err == nil {
			paper := int64(9) // as Excel numbers them
			if o.Paper == Letter {
				paper = 1
			}
			docx, err = xlsxdocx.ToDocx(out, paper, o.SkipBlank)
		}
	}
	if bytes.HasPrefix(file, []byte("\xd0\xcf\x11\xe0")) {
		var streams map[string][]byte
		streams, err = cfb.Streams(file)
		has := func(name string) bool { _, ok := streams[name]; return ok }
		switch {
		case err != nil:
			return nil, err
		case has("encryptedpackage"): // a new file with a password
			if file, err = ooxml.Decrypt(streams["encryptioninfo"], streams["encryptedpackage"], ooxml.UsualPassword); err != nil {
				return nil, err
			}
			if !bytes.HasPrefix(file, []byte("PK")) { // and never a locked file in a locked file
				return nil, ErrUnsupported
			}
			return toDocx(ctx, file, o)
		case has("worddocument"):
			next(msdoc.ToDocx)
		case has("workbook"), has("book"):
			next(msxls.ToXlsx)
			sheets()
		case has("powerpoint document"):
			next(msppt.ToPptx)
			next(pptxdocx.ToDocx)
		default:
			return nil, ErrUnsupported
		}
		return one(docx, out), err
	}
	if bytes.HasPrefix(bytes.TrimLeft(file[:min(len(file), 64)], "\xef\xbb\xbf \t\r\n"), []byte(`{\rtf`)) {
		next(rtfdocx.ToDocx)
		return one(docx, out), err
	}
	z, err := ooxml.Open(file)
	if err != nil {
		return nil, ErrUnsupported
	}
	kind, _ := z.Part("mimetype") // only OpenDocument files have it
	switch {
	case bytes.HasPrefix(kind, []byte("application/vnd.oasis.opendocument.text")):
		next(odtdocx.ToDocx)
	case bytes.HasPrefix(kind, []byte("application/vnd.oasis.opendocument.spreadsheet")):
		next(odsxlsx.ToXlsx)
		sheets()
	case bytes.HasPrefix(kind, []byte("application/vnd.oasis.opendocument.presentation")):
		next(odppptx.ToPptx)
		next(pptxdocx.ToDocx)
	case z.Has("xl/workbook.xml"):
		sheets()
	case z.Has("ppt/presentation.xml"):
		next(pptxdocx.ToDocx)
	case !z.Has("[Content_Types].xml"):
		return nil, ErrUnsupported
	default:
		next(htmldocx.Expand)
	}
	return one(docx, out), err
}

func one(docx [][]byte, out []byte) [][]byte {
	if docx == nil {
		return [][]byte{out}
	}
	return docx
}
