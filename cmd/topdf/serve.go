package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/itsgiahung/topdf"
)

const (
	defaultAddr = "127.0.0.1:8080"
	maxUpload   = 32 << 20
	// One conversion may take 512 MB, so only two run at once.
	slots   = 2
	maxTime = 2 * time.Minute
)

const page = `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>topdf</title>
<style>body{font:16px system-ui;max-width:30em;margin:15vh auto;padding:0 1em}input,button{font:inherit;margin:.5em 0}</style>
<h1>topdf</h1><p>Word, Excel, PowerPoint, OpenDocument or RTF to PDF. The file stays on this server.</p>
<form method="post" action="/pdf" enctype="multipart/form-data"><input type="file" name="file" required><br><button>Make PDF</button></form>`

// serve answers until ctx ends.
func serve(ctx context.Context, addr string) error {
	server := &http.Server{Addr: addr, Handler: handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: maxTime, IdleTimeout: time.Minute}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	fmt.Fprintf(os.Stderr, "topdf: listening on http://%s/ (no password: keep it off networks you do not trust)\n", addr)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func handler() http.Handler {
	running := make(chan struct{}, slots)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, page)
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok\n") })
	mux.HandleFunc("POST /pdf", func(w http.ResponseWriter, r *http.Request) {
		file, name, err := upload(w, r)
		var tooBig *http.MaxBytesError
		switch {
		case errors.As(err, &tooBig):
			http.Error(w, "the file is larger than 32 MB", http.StatusRequestEntityTooLarge)
			return
		case err != nil:
			http.Error(w, "no file in the request", http.StatusBadRequest)
			return
		}
		select {
		case running <- struct{}{}:
			defer func() { <-running }()
		case <-r.Context().Done():
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), maxTime)
		defer cancel()
		pdf, err := options.Convert(ctx, file)
		switch {
		case errors.Is(err, topdf.ErrPassword), errors.Is(err, topdf.ErrUnsupported):
			http.Error(w, err.Error(), http.StatusUnsupportedMediaType)
		case err != nil:
			http.Error(w, "cannot convert this file", http.StatusUnprocessableEntity)
		default:
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
			_, _ = w.Write(pdf)
		}
	})
	return mux
}

// upload takes the file from a form field named "file", or the whole body.
func upload(w http.ResponseWriter, r *http.Request) ([]byte, string, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	name := "document.pdf"
	body := io.Reader(r.Body)
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind == "multipart/form-data" {
		part, header, err := r.FormFile("file")
		if err != nil {
			return nil, "", err
		}
		defer part.Close()
		defer func() { _ = r.MultipartForm.RemoveAll() }()
		name = strings.TrimSuffix(header.Filename, filepath.Ext(header.Filename)) + ".pdf"
		body = part
	}
	file, err := io.ReadAll(body)
	if err == nil && len(file) == 0 {
		err = errors.New("empty")
	}
	return file, name, err
}
