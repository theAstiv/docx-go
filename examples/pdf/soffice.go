package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// convertSoffice converts a .docx to PDF with a local LibreOffice. soffice is
// the binary: "soffice" when it is on PATH, or a full path such as
// /usr/bin/soffice or C:\Program Files\LibreOffice\program\soffice.exe. Bound
// the conversion with a context deadline: a document LibreOffice cannot lay
// out can hang it.
//
// soffice has habits that this function works around:
//
//   - Only one LibreOffice process may use a user profile. A second soffice
//     started with the same profile hands its arguments to the first one and
//     exits 0 without converting anything. Each call gets its own profile
//     directory (-env:UserInstallation), so concurrent conversions don't
//     collide. The price is a slower start: LibreOffice creates the profile
//     on every run.
//   - The very first start on a machine also creates shared state (the
//     shared extension repository, the fontconfig cache). Two first starts
//     at once can crash one of them (seen with LibreOffice 7.4). Convert one
//     document on its own before converting in parallel; in a container
//     image, do it at build time.
//   - It writes the PDF into --outdir under the input's base name, and its
//     exit status does not say whether that worked: a file it cannot load can
//     still exit 0. The PDF's presence is what counts.
//   - Without --infilter it falls back to importing an unreadable file as
//     plain text, and "converts" that.
//   - On Linux, soffice is a shell script that starts oosplash, which starts
//     soffice.bin. Killing only the process exec started would leave
//     soffice.bin running, so on Unix the whole process group is killed
//     (killgroup_unix.go).
func convertSoffice(ctx context.Context, soffice string, docx []byte) ([]byte, error) {
	work, err := os.MkdirTemp("", "docx-pdf-")
	if err != nil {
		return nil, err
	}
	// A soffice.bin that outlived a kill may still hold files in work; the
	// leftover temp directory is not worth failing a finished conversion for.
	defer func() { _ = os.RemoveAll(work) }()

	in := filepath.Join(work, "document.docx")
	if err := os.WriteFile(in, docx, 0o600); err != nil {
		return nil, err
	}
	outDir := filepath.Join(work, "out")
	profile := filepath.Join(work, "profile")

	cmd := exec.CommandContext(ctx, soffice,
		"-env:UserInstallation="+fileURL(profile),
		"--headless", "--norestore", "--nologo", "--nofirststartwizard", "--nolockcheck",
		"--infilter=MS Word 2007 XML",
		"--convert-to", "pdf:writer_pdf_Export:"+sofficeImageOptions,
		"--outdir", outDir,
		in,
	)
	var console bytes.Buffer
	cmd.Stdout = &console
	cmd.Stderr = &console
	killGroup(cmd)
	// A child that outlives the kill can hold the output pipes open; don't
	// wait for it forever.
	cmd.WaitDelay = 5 * time.Second

	runErr := cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("soffice: %w", ctx.Err())
	}
	if runErr != nil {
		return nil, fmt.Errorf("soffice: %w: %s", runErr, strings.TrimSpace(console.String()))
	}
	pdf, err := os.ReadFile(filepath.Join(outDir, "document.pdf"))
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(pdf) == 0) {
		return nil, fmt.Errorf("soffice produced no PDF: %s", strings.TrimSpace(console.String()))
	}
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		return nil, errors.New("soffice output is not a PDF")
	}
	return pdf, nil
}

// sofficeImageOptions downsample images to 300 dpi at their size on the page,
// as gotenbergImageOptions do. Whether the PDF export does that without
// being asked depends on the LibreOffice version and profile. The JSON form
// of filter options needs LibreOffice 7.4 or later.
const sofficeImageOptions = `{"ReduceImageResolution":{"type":"boolean","value":"true"},` +
	`"MaxImageResolution":{"type":"long","value":"300"}}`

// fileURL turns an absolute path into the file: URL soffice expects for
// -env:UserInstallation (file:///tmp/p, file:///C:/Users/p).
func fileURL(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // a Windows drive path
	}
	u := url.URL{Scheme: "file", Path: p}
	return u.String()
}
