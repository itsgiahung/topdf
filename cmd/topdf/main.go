// Command topdf turns a Word, Excel, PowerPoint, OpenDocument or RTF file into PDF.
//
//	topdf letter.doc letter.pdf
//	topdf - - < letter.doc > letter.pdf
//	topdf -d out *.docx *.xlsx
//	topdf serve [127.0.0.1:8080]
//	topdf --version
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/itsgiahung/topdf"
)

// options are the same for every file of a run.
var options topdf.Options

const usage = `usage: topdf FILE OUT.pdf          (- is standard input or output)
       topdf -d FOLDER FILE...     many files into FOLDER
       topdf serve [ADDRESS]       convert over HTTP, default ` + defaultAddr + `

Before these: -paper letter    for sheets that name no paper size (default a4)
              -skip-blank      leave out blank pages of sheets

Reads .docx .doc .rtf .odt .xlsx .xls .ods .pptx .ppt .odp, told by their content.
  -h, --help      show this
      --version   show the version`

func main() {
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "-h", "--help":
			fmt.Println(usage)
			return
		case "--version":
			fmt.Println("topdf", version())
			return
		}
	}
	args := os.Args[1:]
	for len(args) > 1 {
		if args[0] == "-skip-blank" {
			options.SkipBlank = true
			args = args[1:]
			continue
		}
		if args[0] != "-paper" {
			break
		}
		switch strings.ToLower(args[1]) {
		case "a4":
			options.Paper = topdf.A4
		case "letter":
			options.Paper = topdf.Letter
		default:
			fmt.Fprintln(os.Stderr, "topdf: -paper is a4 or letter")
			os.Exit(2)
		}
		args = args[2:]
	}
	var task func() error
	switch {
	case len(args) >= 3 && args[0] == "-d":
		task = func() error { return runAll(args[1], args[2:]) }
	// An address has a colon, so a file called serve can still be converted.
	case len(args) == 1 && args[0] == "serve":
		task = func() error { return serve(context.Background(), defaultAddr) }
	case len(args) == 2 && args[0] == "serve" && strings.Contains(args[1], ":"):
		task = func() error { return serve(context.Background(), args[1]) }
	case len(args) == 2 && args[0] != "-d":
		task = func() error { return run(args[0], args[1]) }
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	// One file and then the program ends: collecting garbage more often costs
	// little and keeps the memory smaller. GOGC still has the last word.
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	if err := task(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// version is the tag the program was built from, as Go records it.
func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "unknown"
}

// runAll converts every file into the folder and goes on after one that fails.
func runAll(folder string, files []string) error {
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	used := map[string]bool{}
	failed := 0
	for _, file := range files {
		base := filepath.Base(file)
		name := strings.TrimSuffix(base, filepath.Ext(base)) + ".pdf"
		// a.doc and a.docx must not end up in one file.
		for i := 2; used[strings.ToLower(name)]; i++ {
			name = fmt.Sprintf("%s-%d.pdf", strings.TrimSuffix(base, filepath.Ext(base)), i)
		}
		used[strings.ToLower(name)] = true
		if err := run(file, filepath.Join(folder, name)); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", file, err)
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("topdf: %d of %d files were not converted", failed, len(files))
	}
	return nil
}

func run(from, to string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var file []byte
	var err error
	if from == "-" {
		file, err = io.ReadAll(os.Stdin)
	} else {
		file, err = os.ReadFile(from)
	}
	if err != nil {
		return err
	}
	o := options
	o.MissingFont = func(name string) {
		fmt.Fprintf(os.Stderr, "%s: font %q is not installed, lines may break elsewhere\n", from, name)
	}
	pdf, err := o.Convert(ctx, file)
	if err != nil {
		return err
	}
	if to == "-" {
		_, err = os.Stdout.Write(pdf)
		return err
	}
	return os.WriteFile(to, pdf, 0o644)
}
