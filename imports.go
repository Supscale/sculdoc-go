package sculdoc

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
)

// ImportsService turns PDF and Word documents into templates: a new template whose draft reproduces the document,
// with the sample `importé` and the variable candidates to review in the editor. It requires an API key with
// `publish` access; the events `import.completed` and `import.failed` tell the end of an import.
type ImportsService struct {
	c *Client
}

// ImportOptions are the options of a PDF or Word import. An import creates a template (in FolderID, the root by
// default) whose draft is the imported document. A Word document is imported in `flow` mode only, alone and without
// OCR. Empty fields take the defaults of the API.
type ImportOptions struct {
	// Mode is `flow` (the default: paragraphs, rows, tables and running headers), `zones` (absolute zones) or
	// `background` (the source page as a background, standard profile only).
	Mode string
	// Profile is the output profile of the created template.
	Profile string
	// TemplateName is the name of the created template; the file name by default.
	TemplateName string
	// FolderID is the folder of the created template; required for a key limited to a folder.
	FolderID string
	// TemplateID imports a new draft of this existing template, which replaces its draft (FolderID and TemplateName
	// are then ignored).
	TemplateID string
	// FileName is the name of the uploaded file.
	FileName string
	// OCR reads scanned pages (the text is imported over the page image).
	OCR *bool
	// LLM asks for the semantic pass (names and types of the variables); the setting of the organization when nil.
	LLM *bool
	// Clusters is what to do with a batch whose exemplars follow several models: `reject` (the default) or
	// `largest` (import the largest group).
	Clusters string
}

func (o ImportOptions) fields() fields {
	f := fields{}
	f.set("mode", o.Mode)
	f.set("profile", o.Profile)
	f.set("templateName", o.TemplateName)
	f.set("folderId", o.FolderID)
	f.set("templateId", o.TemplateID)
	f.set("clusters", o.Clusters)
	if o.OCR != nil {
		f["ocr"] = *o.OCR
	}
	if o.LLM != nil {
		f["llm"] = *o.LLM
	}
	return f
}

// ImportFile is one exemplar of a batch import.
type ImportFile struct {
	// PDF is the content of the exemplar.
	PDF []byte
	// FileName is its name.
	FileName string
}

// importUpload is the signed upload of POST /imports/uploads: where to PUT the document of an import.
type importUpload struct {
	UploadID string            `json:"uploadId"`
	URL      string            `json:"url"`
	Method   string            `json:"method"`
	Headers  map[string]string `json:"headers"`
}

const docxMediaType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"

// sourceType recognizes a Word document by its signature: a ZIP package (.docx, .dotx, .docm) or a compound file
// (.doc, a protected package, both refused by the API with their own code); the API reads the type from the bytes
// again.
func sourceType(file []byte) string {
	if bytes.HasPrefix(file, []byte("PK\x03\x04")) || bytes.HasPrefix(file, []byte{0xd0, 0xcf}) {
		return "docx"
	}
	return "pdf"
}

// upload sends a document straight to the storage through a signed URL, never with the API key.
func (s *ImportsService) upload(ctx context.Context, file []byte, kind string) (string, error) {
	var body any
	if kind != "" {
		body = fields{"type": kind}
	}
	up, err := callJSON[importUpload](ctx, s.c, http.MethodPost, "/imports/uploads", body)
	if err != nil {
		return "", err
	}
	method := up.Method
	if method == "" {
		method = http.MethodPut
	}
	req, err := http.NewRequestWithContext(ctx, method, up.URL, bytes.NewReader(file))
	if err != nil {
		return "", err
	}
	for k, v := range up.Headers {
		req.Header.Set(k, v)
	}
	res, err := s.c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		return "", newAPIError(res.StatusCode, raw, res.Header)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	return up.UploadID, nil
}

// Create uploads a PDF or a Word document (50 MB at most) to a signed URL, then creates the import. A Word document
// is recognized by its content.
func (s *ImportsService) Create(ctx context.Context, file []byte, o ImportOptions) (*Import, error) {
	kind := sourceType(file)
	id, err := s.upload(ctx, file, kind)
	if err != nil {
		return nil, err
	}
	f := o.fields()
	f["upload"] = id
	f["fileName"] = o.FileName
	if o.FileName == "" {
		f["fileName"] = "document." + kind
	}
	return callJSON[Import](ctx, s.c, http.MethodPost, "/imports", f)
}

// CreateBatch imports a batch of 2 to 50 PDF exemplars of one model, each uploaded to its signed URL. What varies
// between them is a sure variable, each exemplar becomes a sample, and the pages or blocks missing from some become
// conditional.
func (s *ImportsService) CreateBatch(ctx context.Context, files []ImportFile, o ImportOptions) (*Import, error) {
	uploads := make([]fields, 0, len(files))
	for _, file := range files {
		id, err := s.upload(ctx, file.PDF, "")
		if err != nil {
			return nil, err
		}
		uploads = append(uploads, fields{"upload": id, "fileName": file.FileName})
	}
	f := o.fields()
	f["uploads"] = uploads
	return callJSON[Import](ctx, s.c, http.MethodPost, "/imports", f)
}

// FromAsset imports a PDF already deposited as an asset of the organization (POST /assets), by its SHA-256 digest.
func (s *ImportsService) FromAsset(ctx context.Context, sha256 string, o ImportOptions) (*Import, error) {
	f := o.fields()
	f["asset"] = sha256
	return callJSON[Import](ctx, s.c, http.MethodPost, "/imports", f)
}

// Get returns the status and the report of an import.
func (s *ImportsService) Get(ctx context.Context, id string) (*Import, error) {
	return callJSON[Import](ctx, s.c, http.MethodGet, "/imports/"+segment(id), nil)
}

// ImportListQuery filters and paginates the imports.
type ImportListQuery struct {
	// Status keeps the imports in this status only: queued, running, succeeded or failed.
	Status string
	// TemplateID keeps the imports of this template.
	TemplateID string
	// Mine keeps the imports launched by this API key.
	Mine bool
	// Limit is the size of the page (50 by default, 200 at most).
	Limit int
	// Cursor is the NextCursor of the previous page.
	Cursor string
}

// List returns one page of imports; pass NextCursor as Cursor for the next one.
func (s *ImportsService) List(ctx context.Context, q ImportListQuery) (*ImportList, error) {
	values := map[string]string{"status": q.Status, "templateId": q.TemplateID, "cursor": q.Cursor}
	if q.Mine {
		values["mine"] = "true"
	}
	if q.Limit > 0 {
		values["limit"] = strconv.Itoa(q.Limit)
	}
	return callJSON[ImportList](ctx, s.c, http.MethodGet, "/imports"+query(values), nil)
}

// Candidates returns the variable candidates of an import: status `safe`, `suspect` (to confirm) or empty for all.
func (s *ImportsService) Candidates(ctx context.Context, id, status string) (*ImportCandidates, error) {
	return callJSON[ImportCandidates](ctx, s.c, http.MethodGet, "/imports/"+segment(id)+"/candidates"+query(map[string]string{"status": status}), nil)
}

// Wait polls an import until it ends and returns the succeeded import. A failed import is an [*ImportFailedError];
// a wait that ends first is an [*ImportTimeoutError] (the import goes on).
func (s *ImportsService) Wait(ctx context.Context, id string, o WaitOptions) (*Import, error) {
	return poll(ctx, o,
		func(ctx context.Context) (*Import, error) { return s.Get(ctx, id) },
		func(i *Import) (bool, error) {
			switch i.Status {
			case "succeeded":
				return true, nil
			case "failed":
				return true, &ImportFailedError{Import: i}
			}
			return false, nil
		},
		func(i *Import) error { return &ImportTimeoutError{Import: i} },
	)
}

// Run creates an import and waits for its end.
func (s *ImportsService) Run(ctx context.Context, file []byte, o ImportOptions, w WaitOptions) (*Import, error) {
	imp, err := s.Create(ctx, file, o)
	if err != nil {
		return nil, err
	}
	return s.Wait(ctx, imp.Id, w)
}

// RunBatch creates a batch import and waits for its end.
func (s *ImportsService) RunBatch(ctx context.Context, files []ImportFile, o ImportOptions, w WaitOptions) (*Import, error) {
	imp, err := s.CreateBatch(ctx, files, o)
	if err != nil {
		return nil, err
	}
	return s.Wait(ctx, imp.Id, w)
}
