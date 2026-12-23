// Command topdf turns a Word, Excel, PowerPoint, OpenDocument or RTF file into PDF.
//
//	topdf letter.doc letter.pdf
//	topdf - - < letter.doc > letter.pdf
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/itsgiahung/topdf"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: topdf FILE OUT.pdf   (- is standard input or output)")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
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
