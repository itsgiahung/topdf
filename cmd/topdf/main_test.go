package main

import (
	"bytes"
	"os"
	"path/filepath"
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
