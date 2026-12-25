// Package docxpdf turns .docx files into PDF with docxide-pdf, a Rust program
// (Apache-2.0) that follows Word closely: tables, charts, drawn shapes, EMF and
// WMF pictures. It runs as WebAssembly inside this process, without files,
// network or clock, so a bad document can at most fail. wasm/ holds the source.
package docxpdf

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/h0rn3t/docx2pdf/document/fonts"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/experimental"
)

//go:embed docxide.wasm.gz
var packed []byte

const (
	maxPages = 512 << 20 >> 16 // 512 MB; a book of 150 pages takes 44
	maxTime  = 2 * time.Minute // the same book takes 4 seconds, 40 on a slow phone
)

type program struct {
	runtime wazero.Runtime
	module  wazero.CompiledModule
}

// load prepares the program, once. Turning it into machine code takes a second
// and 300 MB, so the result is kept on disk for the next process.
var load = sync.OnceValues(prepare)

func prepare() (*program, error) {
	z, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	code, err := io.ReadAll(z)
	if err != nil {
		return nil, err
	}
	if dir := cacheDir(); dir != "" {
		if cache, err := wazero.NewCompilationCacheWithDir(dir); err == nil {
			if p, err := compile(code, cache); err == nil {
				return p, nil
			}
			_ = os.RemoveAll(dir) // damaged, or the disk is full
		}
	}
	return compile(code, nil)
}

// compile tries again elsewhere in memory when Android refuses to run code from
// a place: next to Go's own memory the kernel joins the two, and takes the code
// for a stack.
func compile(code []byte, cache wazero.CompilationCache) (p *program, err error) {
	for range 5 {
		if p, err = compileOnce(code, cache); !errors.Is(err, fs.ErrPermission) {
			break
		}
		block(16 << 20) // less than the code, so that it takes the same place
		block(1)
	}
	return p, err
}

func compileOnce(code []byte, cache wazero.CompilationCache) (p *program, err error) {
	defer func() {
		if r := recover(); r != nil { // wazero does so for its own small pieces of code
			var ok bool
			if err, ok = r.(error); !ok {
				err = fmt.Errorf("wazero: %v", r)
			}
		}
	}()
	// One worker: a second one halves the second or so this takes, once for each
	// version, and needs 60 MB more.
	ctx := experimental.WithCompilationWorkers(context.Background(), 1)
	config := wazero.NewRuntimeConfig()
	if runtime.GOOS == "android" && runtime.GOARCH == "arm64" {
		// wazero would interpret there, ten times slower, though its compiler works as on Linux.
		config = wazero.NewRuntimeConfigCompiler()
	}
	config = config.WithMemoryLimitPages(maxPages)
	if cache != nil {
		config = config.WithCompilationCache(cache)
	}
	r := wazero.NewRuntimeWithConfig(ctx, config)
	if _, err := r.NewHostModuleBuilder("go").NewFunctionBuilder().WithFunc(tick).Export("tick").Instantiate(ctx); err != nil {
		return nil, err
	}
	module, err := r.CompileModule(ctx, code)
	if err != nil {
		_ = r.Close(ctx)
		return nil, err
	}
	return &program{r, module}, nil
}

// cacheDir is a folder of this user, since code from it is run: root with the
// HOME of someone else gets none.
// It is named after the program. The folders of earlier versions go after a
// month: topdf and the station may be of different ones.
func cacheDir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	base = filepath.Join(base, "opencapt-topdf")
	dir := filepath.Join(base, fmt.Sprintf("%x", sha256.Sum256(packed))[:16])
	_, err = os.Stat(dir)
	if os.MkdirAll(dir, 0o700) != nil || !ours(filepath.Dir(base)) || !ours(base) || !ours(dir) {
		return ""
	}
	if err != nil {
		others, _ := os.ReadDir(base)
		for _, other := range others {
			if info, err := other.Info(); err == nil && time.Since(info.ModTime()) > 30*24*time.Hour {
				_ = os.RemoveAll(filepath.Join(base, other.Name()))
			}
		}
	}
	return dir
}

// tick is called every few milliseconds, see wasm/guard.py. A panic is how
// wazero ends a call from inside.
func tick(ctx context.Context) {
	if err := ctx.Err(); err != nil {
		panic(err)
	}
	runtime.Gosched()
}

// Convert gives the PDF of a .docx file, or of several that follow one another:
// one alone would need too much memory where there are very many table cells.
func Convert(ctx context.Context, docx ...[]byte) ([]byte, error) {
	return Report(ctx, func(string) {}, docx...)
}

// Report is Convert that also names each font a file asks for when neither it
// nor one of the same widths is there.
func Report(ctx context.Context, missing func(font string), docx ...[]byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, maxTime)
	defer cancel()
	var out [][]byte
	told := map[string]bool{}
	for _, part := range docx {
		pdf, lacks, err := convert(ctx, part)
		if err != nil {
			return nil, err
		}
		for _, font := range lacks {
			if family := strings.ToLower(font); !told[family] && !fits(family) {
				told[family] = true
				missing(font)
			}
		}
		out = append(out, pdf)
	}
	return join(out)
}

// fits tells whether text in a font takes the room it should: the font is here,
// or one with letters as wide.
func fits(family string) bool {
	switch family {
	case "times new roman", "arial", "calibri", "courier new", "cambria":
		return true
	}
	f := face{family: family}
	_, known := widths()[f]
	return known || index()[f] != ""
}

func convert(ctx context.Context, docx []byte) (pdf []byte, missing []string, err error) {
	defer func() {
		if r := recover(); r != nil { // wazero does so when there is no memory to start with
			pdf, missing, err = nil, nil, fmt.Errorf("docxide: %v", r)
		}
	}()
	p, err := load()
	if err != nil {
		return nil, nil, err
	}
	ctx = experimental.WithMemoryAllocator(ctx, experimental.MemoryAllocatorFunc(allocate))
	m, err := p.runtime.InstantiateModule(ctx, p.module, wazero.NewModuleConfig().WithName(""))
	if err != nil {
		return nil, nil, err
	}
	defer m.Close(context.WithoutCancel(ctx))

	call := func(name string, args ...uint64) uint32 {
		if err != nil {
			return 0
		}
		var out []uint64
		if out, err = m.ExportedFunction(name).Call(ctx, args...); len(out) == 0 {
			return 0
		}
		return uint32(out[0])
	}
	give := func(name string, data []byte) uint32 {
		at := call("room", uint64(len(data)))
		if err == nil && !m.Memory().Write(at, data) {
			err = errors.New("no room")
		}
		return call(name, uint64(at), uint64(len(data)))
	}
	for _, font := range append(builtIn(), installed(docx)...) {
		give("font", font)
	}
	done := give("docx", docx)
	out, ok := m.Memory().Read(call("out"), call("out_len"))
	if err == nil && !ok {
		err = errors.New("no result")
	}
	if err == nil && done == 0 {
		err = errors.New(string(out))
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if err != nil {
		return nil, nil, fmt.Errorf("docxide: %.200s", err)
	}
	pdf = bytes.Clone(out) // the memory goes away with the module
	call("missing")
	if names, ok := m.Memory().Read(call("out"), call("out_len")); ok && err == nil && len(names) > 0 {
		missing = strings.Split(string(names), "\n")
	}
	return pdf, missing, nil
}

// builtIn are as wide as Times New Roman, Arial, Calibri and Courier New. They
// are made once; the engine gets a copy.
var builtIn = sync.OnceValue(func() (out [][]byte) {
	for _, family := range fonts.Families {
		for _, bold := range []bool{false, true} {
			upright := fonts.Bytes(family, bold, false)
			if family == fonts.Carlito {
				upright = mend(upright)
			}
			out = append(out, upright, fonts.Bytes(family, bold, true))
		}
	}
	return slices.Clip(out) // appending to it must not write into it
})
