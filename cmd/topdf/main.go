// Command topdf turns a Word, Excel, PowerPoint, OpenDocument or RTF file into PDF.
//
//	topdf letter.doc letter.pdf
//	topdf - - < letter.doc > letter.pdf
//	topdf --version
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"

	"github.com/itsgiahung/topdf"
)

const usage = `usage: topdf FILE OUT.pdf   (- is standard input or output)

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
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	// One file and then the program ends: collecting garbage more often costs
	// little and keeps the memory smaller. GOGC still has the last word.
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	if err := run(os.Args[1], os.Args[2]); err != nil {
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
	pdf, err := topdf.Convert(ctx, file)
	if err != nil {
		return err
	}
	if to == "-" {
		_, err = os.Stdout.Write(pdf)
		return err
	}
	return os.WriteFile(to, pdf, 0o644)
}
