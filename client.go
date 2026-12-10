package sculdoc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
)

// Version of this client, sent in the User-Agent header.
const Version = "0.5.0"

// Client is a client of the Sculdoc API, authenticated with an API key of the organization. It is safe for concurrent
// use.
type Client struct {
	base      string
	apiKey    string
	http      *http.Client
	onWarning func(Warning)
	userAgent string

	// Imports turns PDF and Word documents into templates (API key with `publish` access).
	Imports *ImportsService
	// Sign sends PDFs for signature with Sculdoc Sign: envelopes, recipients, documents, evidence and the public
	// verification of a signed PDF (API key with `sign` access).
	Sign *SignService
}

// Option configures a [Client].
type Option func(*Client)

// WithHTTPClient sets the HTTP client of every request (proxy, timeouts, instrumentation, tests);
// [net/http.DefaultClient] by default. Renders are streamed: prefer a timeout on the context of a call to
// [net/http.Client.Timeout], which also bounds the reading of the PDF.
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) { c.http = h }
}

// WithWarningHandler receives the warnings of the API, e.g. `version.latest` when a call does not pin a version. By
// default they are logged by [log/slog] at the warning level.
func WithWarningHandler(f func(Warning)) Option {
	return func(c *Client) { c.onWarning = f }
}

// New returns a client of the API at baseURL, the origin of the API without the /v1 prefix (added by the client),
// e.g. https://sculdoc.com. apiKey is sent in the x-api-key header.
func New(baseURL, apiKey string, opts ...Option) *Client {
	c := &Client{
		base:      strings.TrimRight(baseURL, "/") + "/v1",
		apiKey:    apiKey,
		http:      http.DefaultClient,
		userAgent: "sculdoc-client-go/" + Version,
		onWarning: func(w Warning) { slog.Warn("sculdoc: "+w.Message, "code", w.Code) },
	}
	for _, o := range opts {
		o(c)
	}
	c.Imports = &ImportsService{c: c}
	c.Sign = &SignService{c: c}
	return c
}

func (c *Client) warn(warnings []Warning) {
	for _, w := range warnings {
		c.onWarning(w)
	}
}

// CallOption is an option of one request.
type CallOption func(*callOptions)

type callOptions struct {
	idempotencyKey string
	accept         string
}

// WithIdempotencyKey makes a render or a job idempotent: a replay with the same key within 24 hours returns the first
// result, and the same key with a different request is a 409 ([ErrConflict]).
func WithIdempotencyKey(key string) CallOption {
	return func(o *callOptions) { o.idempotencyKey = key }
}

// WithAccept sets the Accept header of a [Client.Call] (application/json by default), e.g. application/pdf.
func WithAccept(mediaType string) CallOption {
	return func(o *callOptions) { o.accept = mediaType }
}

// Call calls any operation of the API, with the authentication and the typed errors of the client; prefer the
// dedicated methods. path is the path after /v1, e.g. /engines, with its query string. body, when not nil, is sent as
// JSON. Any non-2xx answer is an [*APIError]; otherwise the caller closes the body of the response.
func (c *Client) Call(ctx context.Context, method, path string, body any, opts ...CallOption) (*http.Response, error) {
	var reader io.Reader
	contentType := ""
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("sculdoc: encoding the request body: %w", err)
		}
		reader = bytes.NewReader(encoded)
		contentType = "application/json"
	}
	return c.do(ctx, method, path, contentType, reader, opts...)
}

// do sends a request whose body, when not nil, is of the given content type (JSON, multipart…), with the
// authentication of the client; any non-2xx answer is an [*APIError].
func (c *Client) do(ctx context.Context, method, path, contentType string, body io.Reader, opts ...CallOption) (*http.Response, error) {
	o := callOptions{accept: "application/json"}
	for _, f := range opts {
		f(&o)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("Accept", o.accept)
	req.Header.Set("User-Agent", c.userAgent)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if o.idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", o.idempotencyKey)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		defer res.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		return nil, newAPIError(res.StatusCode, raw, res.Header)
	}
	return res, nil
}

// CallJSON calls any operation of the API like [Client.Call] and decodes its JSON answer into out (a pointer to a
// model of the API, a map or any value encoding/json decodes), unless out is nil.
func (c *Client) CallJSON(ctx context.Context, method, path string, body, out any, opts ...CallOption) error {
	res, err := c.Call(ctx, method, path, body, opts...)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if out == nil {
		_, err = io.Copy(io.Discard, res.Body)
		return err
	}
	if err := json.NewDecoder(res.Body).Decode(out); err != nil {
		return fmt.Errorf("sculdoc: decoding the answer of %s %s: %w", method, path, err)
	}
	return nil
}

// callJSON is CallJSON into a new T, nil on error.
func callJSON[T any](ctx context.Context, c *Client, method, path string, body any, opts ...CallOption) (*T, error) {
	var out T
	if err := c.CallJSON(ctx, method, path, body, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

// segment escapes one segment of a path.
func segment(s string) string {
	return url.PathEscape(s)
}

// query encodes the non-empty values of a query string, with its leading "?" when there is one.
func query(values map[string]string) string {
	q := url.Values{}
	for k, v := range values {
		if v != "" {
			q.Set(k, v)
		}
	}
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}
