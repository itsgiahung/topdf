package main

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The program writes a PDF to a file and to standard output, and says why not.
func TestRun(t *testing.T) {
	in := filepath.Join(t.TempDir(), "a.rtf")
	if err := os.WriteFile(in, []byte(`{\rtf1 hello}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out := in + ".pdf"
	if err := run(in, out); err != nil {
		t.Fatal(err)
	}
	if pdf, err := os.ReadFile(out); err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Errorf("%v, %.10q", err, pdf)
	}
	stdin, stdout := os.Stdin, os.Stdout
	defer func() { os.Stdin, os.Stdout = stdin, stdout }()
	var err error
	if os.Stdin, err = os.Open(in); err != nil {
		t.Fatal(err)
	}
	if os.Stdout, err = os.Create(out); err != nil {
		t.Fatal(err)
	}
	if err := run("-", "-"); err != nil {
		t.Error(err)
	}
	if run(in+".none", out) == nil || run(out+".none", out) == nil {
		t.Error("a missing file is not reported")
	}
	if err := os.WriteFile(in, []byte("plain words"), 0o600); err != nil {
		t.Fatal(err)
	}
	if run(in, out) == nil {
		t.Error("an unknown kind is not reported")
	}
}

func TestVersion(t *testing.T) {
	if version() == "" {
		t.Error("no version")
	}
}

// Every file gets its own PDF, and one that fails does not stop the others.
func TestRunAll(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for name, text := range map[string]string{"a.rtf": `{\rtf1 one}`, "a.doc": `{\rtf1 two}`, "bad.doc": "plain words"} {
		files = append(files, filepath.Join(dir, name))
		if err := os.WriteFile(files[len(files)-1], []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(dir, "out")
	if err := runAll(out, files); err == nil {
		t.Error("the bad file is not reported")
	}
	if made, _ := filepath.Glob(filepath.Join(out, "*.pdf")); len(made) != 2 {
		t.Errorf("made %v", made)
	}
}

func TestServe(t *testing.T) {
	server := httptest.NewServer(handler())
	defer server.Close()
	post := func(kind string, body []byte) (int, string, []byte) {
		res, err := http.Post(server.URL+"/pdf", kind, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Content-Disposition"), data
	}
	rtf := []byte(`{\rtf1 hello}`)
	if code, _, data := post("application/octet-stream", rtf); code != 200 || !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Errorf("body: %d %.20q", code, data)
	}
	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	part, _ := w.CreateFormFile("file", "đơn xin.rtf")
	_, _ = part.Write(rtf)
	_ = w.Close()
	if code, name, data := post(w.FormDataContentType(), form.Bytes()); code != 200 || !bytes.HasPrefix(data, []byte("%PDF-")) || !strings.Contains(name, ".pdf") {
		t.Errorf("form: %d %q %.20q", code, name, data)
	}
	for body, want := range map[string]int{"": 400, "plain words": 415, strings.Repeat("x", maxUpload+1): 413} {
		if code, _, _ := post("text/plain", []byte(body)); code != want {
			t.Errorf("%.10q: %d, want %d", body, code, want)
		}
	}
	res, err := http.Get(server.URL + "/")
	if err != nil || res.StatusCode != 200 {
		t.Fatal(err)
	}
	res.Body.Close()
}
