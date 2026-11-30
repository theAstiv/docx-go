package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
)

// convertGotenberg converts a .docx to PDF with a Gotenberg server
// (https://gotenberg.dev): a multipart POST of the file to
// /forms/libreoffice/convert, which answers with the PDF. baseURL is the
// server's root, such as http://localhost:3000. fields are the route's form
// options, such as "maxImageResolution": "300" (see gotenbergImageOptions).
// Bound the request with a context deadline; Gotenberg also has its own
// (--api-timeout, 30 s by default).
func convertGotenberg(ctx context.Context, client *http.Client, baseURL string, docx []byte, fields map[string]string) ([]byte, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for name, value := range fields {
		if err := form.WriteField(name, value); err != nil {
			return nil, fmt.Errorf("gotenberg: %w", err)
		}
	}
	// Gotenberg reads the file type from the name's extension.
	part, err := form.CreateFormFile("files", "document.docx")
	if err != nil {
		return nil, fmt.Errorf("gotenberg: %w", err)
	}
	if _, err := part.Write(docx); err != nil {
		return nil, fmt.Errorf("gotenberg: %w", err)
	}
	if err := form.Close(); err != nil {
		return nil, fmt.Errorf("gotenberg: %w", err)
	}

	endpoint := strings.TrimSuffix(baseURL, "/") + "/forms/libreoffice/convert"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return nil, fmt.Errorf("gotenberg: %w", err)
	}
	req.Header.Set("Content-Type", form.FormDataContentType())

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gotenberg: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("gotenberg: %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	pdf, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("gotenberg: %w", err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		return nil, errors.New("gotenberg: the response is not a PDF")
	}
	return pdf, nil
}

// gotenbergImageOptions downsample images to 300 dpi at their size on the
// page. Gotenberg 8 otherwise writes them into the PDF at full resolution.
// maxImageResolution accepts 75, 150, 300, 600 or 1200.
var gotenbergImageOptions = map[string]string{
	"reduceImageResolution": "true",
	"maxImageResolution":    "300",
}
