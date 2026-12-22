package topdf_test

import (
	"context"
	"errors"
	"log"
	"os"

	"github.com/itsgiahung/OpenCAPT/topdf"
)

func ExampleConvert() {
	file, err := os.ReadFile("letter.doc")
	if err != nil {
		log.Fatal(err)
	}
	pdf, err := topdf.Convert(context.Background(), file)
	if errors.Is(err, topdf.ErrPassword) {
		log.Fatal("take the password off first")
	}
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("letter.pdf", pdf, 0o644); err != nil {
		log.Fatal(err)
	}
}
