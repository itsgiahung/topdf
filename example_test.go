package topdf_test

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/itsgiahung/topdf"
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

// An upload service: the body is an Office file, the answer its PDF. Size, the
// number of conversions at once and time are all limited.
func ExampleConvert_server() {
	slots := make(chan struct{}, 2)
	http.HandleFunc("POST /pdf", func(w http.ResponseWriter, r *http.Request) {
		file, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 20<<20))
		if err != nil {
			http.Error(w, "too big", http.StatusRequestEntityTooLarge)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-r.Context().Done():
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		pdf, err := topdf.Convert(ctx, file)
		switch {
		case errors.Is(err, topdf.ErrPassword), errors.Is(err, topdf.ErrUnsupported):
			http.Error(w, err.Error(), http.StatusUnsupportedMediaType)
		case err != nil:
			http.Error(w, "cannot convert this file", http.StatusUnprocessableEntity)
		default:
			w.Header().Set("Content-Type", "application/pdf")
			w.Write(pdf)
		}
	})
	server := &http.Server{Addr: "127.0.0.1:8080", ReadTimeout: time.Minute}
	log.Fatal(server.ListenAndServe())
}

// Old Vietnamese text is converted all the same; this only tells that other
// programs need the old fonts to show it.
func ExampleOldVietnamese() {
	file, err := os.ReadFile("letter.doc")
	if err != nil {
		log.Fatal(err)
	}
	if topdf.OldVietnamese(context.Background(), file) {
		log.Print("typed in .VnTime or VNI-Times")
	}
}
