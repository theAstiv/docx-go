package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/docx"
)

func openFile(t *testing.T, path string) *docx.Document {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := docx.OpenBytes(data)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return doc
}

func TestRunDefaultOutput(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(in, []byte("# Notes\n\n[rel](x.md)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{in}, nil, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if got := openFile(t, filepath.Join(dir, "notes.docx")).Text(); got != "Notes\nrel\n" {
		t.Errorf("text %q", got)
	}
	// Warnings name the input and the line.
	if want := in + `: line 3: link to "x.md" skipped`; !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr %q, want %q", stderr.String(), want)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout %q", stdout.String())
	}
}

func TestRunStdinStdout(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-o", "-", "-"}, strings.NewReader("hello *world*\n"), &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	doc, err := docx.OpenBytes(stdout.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Text(); got != "hello world\n" {
		t.Errorf("text %q", got)
	}
}

func TestRunReference(t *testing.T) {
	dir := t.TempDir()
	refPath := filepath.Join(dir, "ref.docx")
	var buf bytes.Buffer
	if err := reference(t).Save(&buf); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(refPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(dir, "in.md")
	if err := os.WriteFile(in, []byte("# T\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.docx")
	var stderr bytes.Buffer
	if code := run([]string{"-reference", refPath, "-o", out, in}, nil, nil, &stderr); code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	doc := openFile(t, out)
	if got := doc.Text(); got != "T\n" {
		t.Errorf("text %q", got)
	}
	if w := doc.LastSection().PageWidth(); w == nil || *w != docx.Mm(210) {
		t.Errorf("page width %v, want the reference's A4", w)
	}
}

func TestRunErrors(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.md")
	if err := os.WriteFile(in, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	notDocx := filepath.Join(dir, "bad.docx")
	if err := os.WriteFile(notDocx, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no input", nil, "usage:"},
		{"two inputs", []string{in, in}, "usage:"},
		{"stdin without -o", []string{"-"}, "-o is required"},
		{"missing input", []string{filepath.Join(dir, "nope.md")}, "nope.md"},
		{"missing reference", []string{"-reference", filepath.Join(dir, "nope.docx"), in}, "nope.docx"},
		{"bad reference", []string{"-reference", notDocx, in}, "bad.docx"},
		{"unwritable output", []string{"-o", filepath.Join(dir, "no", "such", "dir.docx"), in}, "md2docx:"},
		{"unknown flag", []string{"-x", in}, "flag provided but not defined"},
	}
	for _, tt := range tests {
		var stderr bytes.Buffer
		if code := run(tt.args, strings.NewReader(""), &bytes.Buffer{}, &stderr); code != exitError {
			t.Errorf("%s: exit %d, want %d", tt.name, code, exitError)
		}
		if !strings.Contains(stderr.String(), tt.want) {
			t.Errorf("%s: stderr %q, want %q", tt.name, stderr.String(), tt.want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "in.docx")); err == nil {
		t.Error("an output was written for a failed run")
	}
}
