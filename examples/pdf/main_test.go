package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFileURL(t *testing.T) {
	cases := map[string]string{
		"/tmp/docx-pdf-1/profile": "file:///tmp/docx-pdf-1/profile",
		"/tmp/a b/profile":        "file:///tmp/a%20b/profile",
	}
	if runtime.GOOS == "windows" {
		cases = map[string]string{
			`C:\Users\me\AppData\Local\Temp\docx-pdf-1\profile`: "file:///C:/Users/me/AppData/Local/Temp/docx-pdf-1/profile",
			`C:\Temp\a b\profile`:                               "file:///C:/Temp/a%20b/profile",
		}
	}
	for in, want := range cases {
		if got := fileURL(in); got != want {
			t.Errorf("fileURL(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestConvertGotenberg_Request checks the request against a stand-in server:
// a multipart POST to /forms/libreoffice/convert with the file in "files".
func TestConvertGotenberg_Request(t *testing.T) {
	src := []byte("PK fake docx")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/forms/libreoffice/convert" {
			http.Error(w, "wrong route "+r.Method+" "+r.URL.Path, http.StatusNotFound)
			return
		}
		f, h, err := r.FormFile("files")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer f.Close()
		got, _ := io.ReadAll(f)
		if h.Filename != "document.docx" || !bytes.Equal(got, src) {
			http.Error(w, "wrong file "+h.Filename, http.StatusBadRequest)
			return
		}
		if v := r.FormValue("maxImageResolution"); v != "300" {
			http.Error(w, "maxImageResolution = "+v, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-1.7\n%stub"))
	}))
	defer srv.Close()

	pdf, err := convertGotenberg(context.Background(), srv.Client(), srv.URL+"/", src, gotenbergImageOptions)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Errorf("got %q", pdf)
	}
}

func TestConvertGotenberg_Error(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "LibreOffice failed to process a document", http.StatusBadRequest)
	}))
	defer srv.Close()

	_, err := convertGotenberg(context.Background(), srv.Client(), srv.URL, []byte("x"), nil)
	if err == nil || !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "failed to process") {
		t.Errorf("err = %v, want the status and the server's message", err)
	}
}

// TestSoffice converts the sample with a real LibreOffice: SOFFICE names the
// binary (for example SOFFICE=soffice). After one conversion on its own (the
// warm-up convertSoffice's doc asks for), two run at once, which fails when
// they share a profile.
func TestSoffice(t *testing.T) {
	soffice := os.Getenv("SOFFICE")
	if soffice == "" {
		t.Skip("set SOFFICE to the soffice binary to run")
	}
	src, err := sample()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if _, err := convertSoffice(ctx, soffice, src); err != nil {
		t.Fatalf("warm-up: %v", err)
	}

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = convertSoffice(ctx, soffice, src)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("conversion %d: %v", i, err)
		}
	}
}

func TestSoffice_NotADocx(t *testing.T) {
	soffice := os.Getenv("SOFFICE")
	if soffice == "" {
		t.Skip("set SOFFICE to the soffice binary to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if _, err := convertSoffice(ctx, soffice, []byte("not a docx")); err == nil {
		t.Error("converted a file that is not a .docx")
	}
}

func TestSoffice_Timeout(t *testing.T) {
	soffice := os.Getenv("SOFFICE")
	if soffice == "" {
		t.Skip("set SOFFICE to the soffice binary to run")
	}
	src, err := sample()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = convertSoffice(ctx, soffice, src)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want context.DeadlineExceeded", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("returned after %v; the kill did not stop soffice", d)
	}
}

// TestGotenberg converts the sample with a real Gotenberg server:
// GOTENBERG_URL is its root, for example http://localhost:3000.
func TestGotenberg(t *testing.T) {
	base := os.Getenv("GOTENBERG_URL")
	if base == "" {
		t.Skip("set GOTENBERG_URL to a Gotenberg server to run")
	}
	src, err := sample()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := convertGotenberg(ctx, http.DefaultClient, base, src, gotenbergImageOptions); err != nil {
		t.Fatal(err)
	}
}
