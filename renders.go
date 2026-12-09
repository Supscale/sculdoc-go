package sculdoc

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// RenderedPDF is a synchronous render: the PDF as a stream, and what the API reported about it. Read Body once (or
// call [RenderedPDF.Bytes] or [RenderedPDF.Save]), then close it.
type RenderedPDF struct {
	// RenderID is the id of the render and of the stored document ([Client.GetDocument] returns a signed URL later);
	// with the retention `none` or `until_download`, the document is not stored (this response was its download).
	RenderID string
	// Retention is the retention applied to the document: `organization`, `legal`, `days`, `until_download` or
	// `none`; empty when the API did not tell.
	Retention string
	// Version is the version that was rendered (`latest` resolved); 0 when the API did not tell.
	Version int
	// Pages is the page count of the PDF; 0 when the API did not tell.
	Pages int
	// SHA256 is the SHA-256 digest of the PDF, in hexadecimal.
	SHA256 string
	// Warnings of the API (also passed to the warning handler).
	Warnings []Warning
	// Body is the PDF, streamed.
	Body io.ReadCloser
}

// Bytes reads the whole PDF and closes the stream.
func (p *RenderedPDF) Bytes() ([]byte, error) {
	defer p.Body.Close()
	return io.ReadAll(p.Body)
}

// Save streams the PDF to the file at path and closes the stream; it returns the number of bytes written.
func (p *RenderedPDF) Save(path string) (int64, error) {
	defer p.Body.Close()
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, p.Body)
	return n, errors.Join(err, f.Close())
}

// Close releases the connection (the rest of the PDF, if any, is not read).
func (p *RenderedPDF) Close() error {
	return p.Body.Close()
}

// Render renders one document synchronously; the PDF is streamed. Larger documents and batches go through jobs
// ([Client.RunJob]). Data refused by the contract of the version is an [*APIError] matching [ErrValidation]
// (`data.invalid`, with its issues), a refused retention one too (`retention.*`); the replay of the idempotency key of
// a document not kept matches [ErrGone] (`document.not_retained`, with [APIError.Render]).
func (c *Client) Render(ctx context.Context, r RenderRequest, opts ...CallOption) (*RenderedPDF, error) {
	res, err := c.Call(ctx, http.MethodPost, "/renders", r.body(), append([]CallOption{WithAccept("application/pdf")}, opts...)...)
	if err != nil {
		return nil, err
	}
	resolved := res.Header.Get("X-Sculdoc-Version-Resolved")
	warnings := warningsOfHeader(res.Header.Get("X-Sculdoc-Warning"), resolved)
	c.warn(warnings)
	version, _ := strconv.Atoi(resolved)
	pages, _ := strconv.Atoi(res.Header.Get("X-Sculdoc-Pages"))
	return &RenderedPDF{
		RenderID:  res.Header.Get("X-Sculdoc-Render-Id"),
		Retention: res.Header.Get("X-Sculdoc-Retention"),
		Version:   version,
		Pages:     pages,
		SHA256:    res.Header.Get("X-Sculdoc-Pdf-Sha256"),
		Warnings:  warnings,
		Body:      res.Body,
	}, nil
}

// The warnings of a render come in a header (its body is the PDF): codes separated by commas.
func warningsOfHeader(header, resolved string) []Warning {
	var out []Warning
	for _, code := range strings.Split(header, ",") {
		code = strings.TrimSpace(code)
		if code == "" {
			continue
		}
		message := code
		if code == "version.latest" {
			if resolved == "" {
				resolved = "?"
			}
			message = `version "latest" resolved to ` + resolved + ": pin a version number in production"
		}
		out = append(out, Warning{Code: code, Message: message})
	}
	return out
}

// GetRender returns the details of a render.
func (c *Client) GetRender(ctx context.Context, id string) (*RenderDetail, error) {
	return callJSON[RenderDetail](ctx, c, http.MethodGet, "/renders/"+segment(id), nil)
}

// GetDocument returns a time-limited signed URL of a stored PDF: the id of a render, or of an item of a batch. A
// document kept until its first download has a link of the API served once. A deleted document matches [ErrGone]
// (`document.expired`), and so does a document not kept (`document.not_retained`, with [APIError.Render]).
func (c *Client) GetDocument(ctx context.Context, id string) (*Document, error) {
	return callJSON[Document](ctx, c, http.MethodGet, "/documents/"+segment(id), nil)
}
