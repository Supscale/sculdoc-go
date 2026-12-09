package sculdoc_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sculdoc "github.com/Supscale/sculdoc-go"
)

// seen is one request received by the fake API.
type seen struct {
	method, path, query string
	header              http.Header
	body                map[string]any
	raw                 []byte
}

// fakeAPI answers with the handler of each "METHOD /path" and records the requests.
type fakeAPI struct {
	t        *testing.T
	mu       sync.Mutex
	requests []seen
	routes   map[string]http.HandlerFunc
	server   *httptest.Server
}

func newFakeAPI(t *testing.T, routes map[string]http.HandlerFunc) *fakeAPI {
	f := &fakeAPI{t: t, routes: routes}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		f.mu.Lock()
		f.requests = append(f.requests, seen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone(), body, raw})
		f.mu.Unlock()
		r.Body = io.NopCloser(bytes.NewReader(raw))
		handler, ok := f.routes[r.Method+" "+r.URL.Path]
		if !ok {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeAPI) client(opts ...sculdoc.Option) *sculdoc.Client {
	return sculdoc.New(f.server.URL+"/", "sk_test", opts...)
}

func (f *fakeAPI) last() seen {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[len(f.requests)-1]
}

func jsonAnswer(status int, v any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
}

func job(status string, failure any) map[string]any {
	return map[string]any{
		"id": "job_1", "status": status, "queue": "light", "templateId": "tpl_1", "version": 3,
		"profile": "standard", "callerType": "api_key", "callerId": "key_1", "idempotencyKey": nil,
		"callbackUrl": nil, "renderId": nil, "error": failure, "output": "zip", "progress": nil,
		"createdAt": "2026-11-28T10:00:00.000Z", "startedAt": nil, "finishedAt": nil,
		"retention":  map[string]any{"mode": "organization", "days": 30, "until": nil, "downloadedAt": nil},
		"addedLater": "a field of a newer API",
	}
}

func TestRenderStreamsThePDFWithWhatTheAPIReported(t *testing.T) {
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/renders": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("X-Sculdoc-Render-Id", "r_1")
			w.Header().Set("X-Sculdoc-Version-Resolved", "3")
			w.Header().Set("X-Sculdoc-Pages", "2")
			w.Header().Set("X-Sculdoc-Pdf-Sha256", "abc")
			_, _ = w.Write([]byte("%PDF-1.7"))
		},
	})
	pdf, err := api.client().Render(context.Background(), sculdoc.RenderRequest{
		Template: "invoice",
		Version:  sculdoc.Pinned(3),
		Data:     map[string]any{"number": "INV-0042"},
		Profile:  sculdoc.ProfileArchive,
		Seal:     &sculdoc.Seal{},
	}, sculdoc.WithIdempotencyKey("INV-0042"))
	if err != nil {
		t.Fatal(err)
	}
	if pdf.RenderID != "r_1" || pdf.Version != 3 || pdf.Pages != 2 || pdf.SHA256 != "abc" || len(pdf.Warnings) != 0 {
		t.Fatalf("unexpected render %+v", pdf)
	}
	path := filepath.Join(t.TempDir(), "invoice.pdf")
	if n, err := pdf.Save(path); err != nil || n != 8 {
		t.Fatalf("save: %d, %v", n, err)
	}
	if written, _ := os.ReadFile(path); string(written) != "%PDF-1.7" {
		t.Fatalf("saved %q", written)
	}
	r := api.last()
	if r.header.Get("x-api-key") != "sk_test" || r.header.Get("Accept") != "application/pdf" ||
		r.header.Get("Idempotency-Key") != "INV-0042" || !strings.HasPrefix(r.header.Get("User-Agent"), "sculdoc-client-go/") {
		t.Fatalf("unexpected headers %v", r.header)
	}
	want := `{"data":{"number":"INV-0042"},"profile":"archive","seal":{},"template":"invoice","version":3}`
	if got, _ := json.Marshal(r.body); string(got) != want {
		t.Fatalf("body %s, want %s", got, want)
	}
}

func TestLatestIsReportedAndOmittedFieldsStayAbsent(t *testing.T) {
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/renders": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Sculdoc-Warning", "version.latest")
			w.Header().Set("X-Sculdoc-Version-Resolved", "4")
			_, _ = w.Write([]byte("%PDF"))
		},
	})
	var warnings []sculdoc.Warning
	client := api.client(sculdoc.WithWarningHandler(func(w sculdoc.Warning) { warnings = append(warnings, w) }))
	pdf, err := client.Render(context.Background(), sculdoc.RenderRequest{Template: "invoice", Version: sculdoc.Latest, Sample: "standard"})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := pdf.Bytes(); string(b) != "%PDF" {
		t.Fatalf("pdf %q", b)
	}
	if len(warnings) != 1 || warnings[0].Code != "version.latest" || !strings.Contains(warnings[0].Message, "resolved to 4") {
		t.Fatalf("warnings %+v", warnings)
	}
	if got, _ := json.Marshal(api.last().body); string(got) != `{"sample":"standard","template":"invoice","version":"latest"}` {
		t.Fatalf("body %s", got)
	}
}

func TestRetentionIsSentAsGivenAndTheAppliedOneRead(t *testing.T) {
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/renders": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Sculdoc-Render-Id", "r_2")
			w.Header().Set("X-Sculdoc-Retention", "none")
			_, _ = w.Write([]byte("%PDF"))
		},
		"POST /v1/jobs": func(w http.ResponseWriter, r *http.Request) {
			accepted := job("queued", nil)
			accepted["warnings"] = []any{}
			jsonAnswer(http.StatusAccepted, accepted)(w, r)
		},
	})
	client := api.client()
	ctx := context.Background()
	for _, retention := range []*sculdoc.Retention{sculdoc.RetentionNone(), sculdoc.RetentionDays(30), sculdoc.RetentionUntilDownload(), nil} {
		pdf, err := client.Render(ctx, sculdoc.RenderRequest{Template: "certificate", Version: sculdoc.Pinned(1), Sample: "a", Retention: retention})
		if err != nil {
			t.Fatal(err)
		}
		_ = pdf.Close()
		if pdf.Retention != "none" {
			t.Fatalf("applied retention %q", pdf.Retention)
		}
	}
	if _, err := client.SubmitJob(ctx, sculdoc.JobRequest{Template: "certificate", Version: sculdoc.Pinned(1), Sample: "a", Retention: sculdoc.RetentionUntilDownload()}); err != nil {
		t.Fatal(err)
	}
	want := []string{`{"mode":"none"}`, `{"days":30,"mode":"days"}`, `{"mode":"until_download"}`, "", `{"mode":"until_download"}`}
	for i, w := range want {
		retention, given := api.requests[i].body["retention"]
		got, _ := json.Marshal(retention)
		if (w == "") == given || (given && string(got) != w) {
			t.Fatalf("request %d: retention %s (given %v), want %q", i, got, given, w)
		}
	}
}

func TestADocumentNotRetainedExposesItsRender(t *testing.T) {
	render := map[string]any{
		"id": "r_1", "status": "succeeded", "templateId": "tpl_1", "templateSlug": "certificate", "version": 1,
		"jobId": nil, "callerType": "api_key", "callerId": "key_1", "idempotencyKey": "k", "profile": "standard",
		"pages": 1, "size": 1024, "pdfSha256": "ab", "dataSha256": "cd", "durationMs": 120,
		"manifest": map[string]any{"engine": "typst"}, "error": nil, "dataRetained": false,
		"retention":      map[string]any{"mode": "none", "days": nil, "until": nil, "downloadedAt": nil},
		"documentStored": false, "expiredAt": nil, "createdAt": "2026-11-28T12:00:00.000Z",
	}
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"GET /v1/documents/r_1": jsonAnswer(http.StatusGone, map[string]any{
			"error":     map[string]any{"code": "document.not_retained", "message": "not kept", "issues": []any{}},
			"requestId": "req_3",
			"render":    render,
		}),
		"GET /v1/documents/r_2": jsonAnswer(http.StatusGone, map[string]any{
			"error": map[string]any{"code": "document.expired", "message": "deleted by the retention"},
		}),
	})
	client := api.client()
	ctx := context.Background()
	_, err := client.GetDocument(ctx, "r_1")
	var apiErr *sculdoc.APIError
	if !errors.Is(err, sculdoc.ErrGone) || !errors.As(err, &apiErr) || apiErr.Code != "document.not_retained" || apiErr.RequestID != "req_3" {
		t.Fatalf("expected a document not retained, got %v", err)
	}
	if apiErr.Render == nil || apiErr.Render.PdfSha256.Get() == nil || *apiErr.Render.PdfSha256.Get() != "ab" ||
		apiErr.Render.Retention.Mode != "none" || apiErr.Render.DocumentStored {
		t.Fatalf("unexpected render %+v", apiErr.Render)
	}
	_, err = client.GetDocument(ctx, "r_2")
	if !errors.As(err, &apiErr) || apiErr.Code != "document.expired" || apiErr.Render != nil {
		t.Fatalf("expected a document expired without render, got %v", err)
	}
}

func TestJobsAreWaitedWithBackoff(t *testing.T) {
	polls := 0
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/jobs": func(w http.ResponseWriter, r *http.Request) {
			accepted := job("queued", nil)
			accepted["warnings"] = []any{}
			jsonAnswer(http.StatusAccepted, accepted)(w, r)
		},
		"GET /v1/jobs/job_1": func(w http.ResponseWriter, r *http.Request) {
			polls++
			status := "running"
			if polls == 3 {
				status = "succeeded"
			}
			jsonAnswer(http.StatusOK, job(status, nil))(w, r)
		},
	})
	client := api.client()
	done, err := client.RunJob(context.Background(), sculdoc.JobRequest{
		Template: "certificate",
		Version:  sculdoc.Pinned(1),
		Items:    []sculdoc.BatchItem{{Data: map[string]any{"n": 1}, Filename: "first.pdf"}, {Sample: "standard"}},
		Output:   sculdoc.OutputZip,
	}, sculdoc.WaitOptions{InitialDelay: time.Millisecond, MaxDelay: 2 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != "succeeded" || polls != 3 {
		t.Fatalf("job %s after %d polls", done.Status, polls)
	}
	submitted := api.requests[0].body
	if got, _ := json.Marshal(submitted); string(got) != `{"items":[{"data":{"n":1},"filename":"first.pdf"},{"sample":"standard"}],"output":"zip","template":"certificate","version":1}` {
		t.Fatalf("job body %s", got)
	}
}

func TestFailedAndEndlessJobs(t *testing.T) {
	status := "failed"
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"GET /v1/jobs/job_1": func(w http.ResponseWriter, r *http.Request) {
			var failure any
			if status == "failed" {
				failure = map[string]any{"code": "render.timeout", "message": "the render took too long"}
			}
			jsonAnswer(http.StatusOK, job(status, failure))(w, r)
		},
	})
	client := api.client()
	_, err := client.WaitForJob(context.Background(), "job_1", sculdoc.WaitOptions{})
	var failed *sculdoc.JobFailedError
	if !errors.As(err, &failed) || !strings.Contains(err.Error(), "render.timeout") {
		t.Fatalf("expected a failed job, got %v", err)
	}
	status = "running"
	_, err = client.WaitForJob(context.Background(), "job_1", sculdoc.WaitOptions{Timeout: 5 * time.Millisecond, InitialDelay: time.Millisecond})
	var timeout *sculdoc.JobTimeoutError
	if !errors.As(err, &timeout) || timeout.Job.Status != "running" {
		t.Fatalf("expected a timeout, got %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = client.WaitForJob(ctx, "job_1", sculdoc.WaitOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected the cancellation, got %v", err)
	}
}

func TestErrorsAreTypedByStatus(t *testing.T) {
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/renders": jsonAnswer(http.StatusUnprocessableEntity, map[string]any{
			"error":     map[string]any{"code": "data.invalid", "message": "data refused", "issues": []any{map[string]any{"path": "$.number", "message": "required"}}},
			"requestId": "req_1",
		}),
		"GET /v1/renders/missing": jsonAnswer(http.StatusNotFound, map[string]any{"error": map[string]any{"code": "not_found", "message": "no such render"}}),
		"GET /v1/jobs/limited": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
		},
		"GET /v1/jobs/quota":  jsonAnswer(http.StatusTooManyRequests, map[string]any{"error": map[string]any{"code": "quota.key_renders_per_minute", "message": "slow down", "retryAfter": 30}}),
		"GET /v1/jobs/broken": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
	})
	client := api.client()
	ctx := context.Background()
	_, err := client.Render(ctx, sculdoc.RenderRequest{Template: "invoice", Version: sculdoc.Pinned(1), Data: map[string]any{}})
	var apiErr *sculdoc.APIError
	if !errors.Is(err, sculdoc.ErrValidation) || !errors.As(err, &apiErr) || errors.Is(err, sculdoc.ErrNotFound) {
		t.Fatalf("expected a validation error, got %v", err)
	}
	if apiErr.Code != "data.invalid" || apiErr.RequestID != "req_1" || len(apiErr.Issues) != 1 || apiErr.Issues[0].Path != "$.number" {
		t.Fatalf("unexpected error %+v", apiErr)
	}
	if !strings.Contains(err.Error(), "$.number: required") {
		t.Fatalf("message %q", err.Error())
	}
	if _, err = client.GetRender(ctx, "missing"); !errors.Is(err, sculdoc.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
	if _, err = client.GetJob(ctx, "limited"); !errors.As(err, &apiErr) || apiErr.RetryAfter != 7 || apiErr.Code != "http.429" || !errors.Is(err, sculdoc.ErrRateLimit) {
		t.Fatalf("expected a rate limit from the header, got %v", err)
	}
	if _, err = client.GetJob(ctx, "quota"); !errors.As(err, &apiErr) || apiErr.RetryAfter != 30 {
		t.Fatalf("expected a rate limit from the body, got %v", err)
	}
	if _, err = client.GetJob(ctx, "broken"); !errors.As(err, &apiErr) || apiErr.Status != 502 || errors.Is(err, sculdoc.ErrBadRequest) {
		t.Fatalf("expected a plain API error, got %v", err)
	}
}

func TestContracts(t *testing.T) {
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/validate": jsonAnswer(http.StatusOK, map[string]any{"valid": false, "issues": []any{map[string]any{"path": "$.lab", "message": "required"}}, "warnings": []any{}}),
		"GET /v1/templates": jsonAnswer(http.StatusOK, map[string]any{"templates": []any{}}),
		"GET /v1/templates/certificate/versions/1/schema": jsonAnswer(http.StatusOK, map[string]any{"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object"}),
	})
	client := api.client()
	ctx := context.Background()
	report, err := client.Validate(ctx, sculdoc.ValidateRequest{Template: "certificate", Version: sculdoc.Pinned(1), Data: map[string]any{}})
	if err != nil || report.Valid || report.Issues[0].Path != "$.lab" {
		t.Fatalf("validation %+v, %v", report, err)
	}
	if _, err := client.Templates(ctx, "fld 1"); err != nil || api.last().query != "folderId=fld+1" {
		t.Fatalf("templates: %v, query %q", err, api.last().query)
	}
	schema, err := client.Schema(ctx, "certificate", sculdoc.Pinned(1))
	if err != nil || schema["type"] != "object" {
		t.Fatalf("schema %v, %v", schema, err)
	}
	if _, err := client.Schema(ctx, "certificate", sculdoc.VersionRef{}); err == nil {
		t.Fatal("a missing version should be refused before any request")
	}
}

func TestImportsUploadToTheSignedURLWithoutTheKey(t *testing.T) {
	var put *http.Request
	var uploaded []byte
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		put = r
		uploaded, _ = io.ReadAll(r.Body)
	}))
	t.Cleanup(storage.Close)
	imp := map[string]any{
		"id": "imp_1", "status": "failed", "mode": "flow", "profile": "standard", "templateName": "invoice", "folderId": "fld_1",
		"source": map[string]any{"name": "invoice.pdf", "sha256": "abc", "bytes": 16, "type": "pdf"}, "exemplars": nil,
		"options": map[string]any{"ocr": false, "clusters": "reject", "llm": nil, "form": "auto"}, "reference": nil, "llm": nil,
		"pages": nil, "templateId": nil, "candidates": nil, "warnings": []any{}, "report": nil,
		"error":     map[string]any{"code": "pdf.encrypted", "message": "encrypted"},
		"createdAt": "2026-11-28T10:00:00.000Z", "startedAt": nil, "finishedAt": nil, "links": map[string]string{},
	}
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/imports/uploads": jsonAnswer(http.StatusCreated, map[string]any{
			"uploadId": "01JABCDEFGHJKMNPQRSTVWXYZ0", "type": "pdf", "url": storage.URL + "/bucket/object", "method": "PUT",
			"headers": map[string]string{"content-type": "application/pdf"}, "maxBytes": 50000000, "expiresAt": "2026-11-28T10:15:00Z",
		}),
		"POST /v1/imports":      jsonAnswer(http.StatusAccepted, imp),
		"GET /v1/imports/imp_1": jsonAnswer(http.StatusOK, imp),
	})
	client := api.client()
	llm := false
	_, err := client.Imports.Run(context.Background(), []byte("%PDF-1.7 invoice"), sculdoc.ImportOptions{FileName: "invoice.pdf", FolderID: "fld_1", LLM: &llm}, sculdoc.WaitOptions{})
	var failed *sculdoc.ImportFailedError
	if !errors.As(err, &failed) || !strings.Contains(err.Error(), "pdf.encrypted") {
		t.Fatalf("expected a failed import, got %v", err)
	}
	if put.Method != http.MethodPut || put.Header.Get("x-api-key") != "" || put.Header.Get("Content-Type") != "application/pdf" || string(uploaded) != "%PDF-1.7 invoice" {
		t.Fatalf("unexpected upload %s %v %q", put.Method, put.Header, uploaded)
	}
	if got, _ := json.Marshal(api.requests[0].body); string(got) != `{"type":"pdf"}` {
		t.Fatalf("upload request %s", got)
	}
	if got, _ := json.Marshal(api.requests[1].body); string(got) != `{"fileName":"invoice.pdf","folderId":"fld_1","llm":false,"upload":"01JABCDEFGHJKMNPQRSTVWXYZ0"}` {
		t.Fatalf("import request %s", got)
	}
	if _, err := client.Imports.Create(context.Background(), []byte("PK\x03\x04word"), sculdoc.ImportOptions{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := json.Marshal(api.requests[3].body); string(got) != `{"type":"docx"}` {
		t.Fatalf("a Word document should be announced as such, got %s", got)
	}
}

func TestCallReachesAnyOperation(t *testing.T) {
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"GET /v1/engines": jsonAnswer(http.StatusOK, map[string]any{"engines": []any{map[string]any{"version": "0.15.1"}}}),
	})
	var out struct {
		Engines []struct{ Version string } `json:"engines"`
	}
	if err := api.client().CallJSON(context.Background(), http.MethodGet, "/engines", nil, &out); err != nil || out.Engines[0].Version != "0.15.1" {
		t.Fatalf("engines %+v, %v", out, err)
	}
}
