package sculdoc

import (
	"encoding/json"
	"errors"
	"strconv"

	"github.com/Supscale/sculdoc-go/model"
)

// Models of the API, generated from its OpenAPI document (package model, which has every other one).
type (
	// Warning is a warning of the API (stable code, English message), e.g. `version.latest`.
	Warning = model.Warning
	// RenderDetail is a render with its download link, post-processing and seal details.
	RenderDetail = model.RenderDetail
	// Document is a stored PDF: time-limited signed URL, digest, size and page count.
	Document = model.Document
	// Job is an asynchronous job: status, progress, error, output.
	Job = model.Job
	// JobAccepted is a submitted job, with the warnings of the API.
	JobAccepted = model.JobAccepted
	// JobItem is one document of a batch: status, render id, pages, error.
	JobItem = model.JobItem
	// JobItemsPage is one page of the documents of a batch, and NextCursor (unset on the last page).
	JobItemsPage = model.ListJobItems200Response
	// JobOutput is the signed URL of the output of a batch (ZIP archive or merged PDF).
	JobOutput = model.JobOutput
	// Validation is the result of a dry run: Valid, the issues with their JSON paths, the warnings.
	Validation = model.Validation
	// Template is a template of the organization.
	Template = model.Template
	// VersionSummary is a published version of a template, as listed.
	VersionSummary = model.VersionSummary
	// TemplateVersion is a published version of a template: document, data schema, samples, fingerprints, engine.
	TemplateVersion = model.Version
	// Import is a PDF or Word import: status, options, created template, report.
	Import = model.Import
	// ImportList is one page of imports and the cursor of the next page.
	ImportList = model.ImportList
	// ImportCandidates are the variable candidates of an import, with their counts.
	ImportCandidates = model.ImportCandidates
	// Render is a render as the API keeps it: template, version, digests, manifest, applied retention, whether the
	// document is stored. It comes with the error `document.not_retained` ([APIError.Render]).
	Render = model.Render
)

// Output profiles of a render.
const (
	ProfileStandard   = "standard"
	ProfileArchive    = "archive"    // PDF/A
	ProfileAccessible = "accessible" // PDF/UA
)

// Outputs of a batch.
const (
	OutputZip      = "zip"      // one ZIP archive with an index items.json (the default)
	OutputMerged   = "merged"   // one merged PDF
	OutputSeparate = "separate" // the documents of the items only
)

// VersionRef designates a version of a template: [Pinned] (a number, in production), [Latest] or [Draft].
type VersionRef struct {
	number int
	tag    string
}

// Pinned is the version number n: a pinned caller always gets the same layout and the same data contract.
func Pinned(n int) VersionRef { return VersionRef{number: n} }

var (
	// Latest is the highest published version, accepted with the warning `version.latest` (and refused with
	// `422 version.unpinned` when the organization requires pinned versions): pin a number in production.
	Latest = VersionRef{tag: "latest"}
	// Draft is the draft of the template (API keys with `publish` access).
	Draft = VersionRef{tag: "draft"}
)

var errNoVersion = errors.New("sculdoc: no version: use sculdoc.Pinned(n), sculdoc.Latest or sculdoc.Draft")

// IsZero reports whether no version was given.
func (v VersionRef) IsZero() bool { return v.number <= 0 && v.tag == "" }

// String is the version as it appears in a path: its number, `latest` or `draft`.
func (v VersionRef) String() string {
	if v.tag != "" {
		return v.tag
	}
	return strconv.Itoa(v.number)
}

// MarshalJSON writes the number, or the string `latest` or `draft`.
func (v VersionRef) MarshalJSON() ([]byte, error) {
	if v.IsZero() {
		return nil, errNoVersion
	}
	if v.tag != "" {
		return json.Marshal(v.tag)
	}
	return json.Marshal(v.number)
}

// Seal asks for the advanced electronic seal of the organization (PAdES), when its plan includes it.
type Seal struct {
	// Level is `b-t` or `b-lta`; empty: the level set for the organization.
	Level string
}

// Modes of [Retention] asked for a document.
const (
	RetentionModeDays          = "days"           // kept Days days, at most what the plan keeps
	RetentionModeUntilDownload = "until_download" // deleted after its first download, 24 hours at the latest
	RetentionModeNone          = "none"           // never stored: synchronous renders only
)

// Retention chooses how long the PDF of a render or a job is kept, instead of the setting of the organization: build
// it with [RetentionDays], [RetentionUntilDownload] or [RetentionNone].
type Retention struct {
	// Mode is [RetentionModeDays], [RetentionModeUntilDownload] or [RetentionModeNone].
	Mode string
	// Days is the number of days of [RetentionModeDays] (1 to 3653, bounded by the plan).
	Days int
}

// RetentionDays keeps the PDF n days, at most what the plan keeps (`422 retention.exceeds_plan`).
func RetentionDays(n int) *Retention { return &Retention{Mode: RetentionModeDays, Days: n} }

// RetentionUntilDownload deletes the PDF after its first download, 24 hours at the latest; the response of a
// synchronous render is that download.
func RetentionUntilDownload() *Retention { return &Retention{Mode: RetentionModeUntilDownload} }

// RetentionNone hands the PDF back in the response and never stores it: synchronous renders only
// (`422 retention.async_none` for jobs).
func RetentionNone() *Retention { return &Retention{Mode: RetentionModeNone} }

func (r *Retention) body() fields {
	f := fields{"mode": r.Mode}
	if r.Days > 0 {
		f["days"] = r.Days
	}
	return f
}

// RenderRequest is a synchronous render of one document.
type RenderRequest struct {
	// Template is the slug or the id of the template.
	Template string
	// Version is the version to render: [Pinned] in production.
	Version VersionRef
	// Data follows the contract of the version: a map, or any value encoding/json writes (typed structs).
	Data any
	// Sample is the name of a sample of the version, rendered instead of Data.
	Sample string
	// Profile overrides the output profile of the template: [ProfileStandard], [ProfileArchive], [ProfileAccessible].
	Profile string
	// Locale of the document, e.g. en-GB (the locale of the template by default): dates, numbers and amounts.
	Locale string
	// Seal applies the advanced electronic seal of the organization.
	Seal *Seal
	// Retention is how long the PDF is kept; nil: the setting of the organization.
	Retention *Retention
}

// BatchItem is one document of a batch.
type BatchItem struct {
	// Data follows the contract of the version.
	Data any
	// Sample is the name of a sample of the version, rendered instead of Data.
	Sample string
	// Filename is the name of the file in the archive (.pdf appended when missing), bookmark of the merged document.
	Filename string
	// Metadata are references of the caller, returned with the item and in the index of the archive.
	Metadata map[string]any
}

// JobRequest is an asynchronous job: one document (Data or Sample), or a batch (Items) with its Output.
type JobRequest struct {
	Template string
	Version  VersionRef
	Data     any
	Sample   string
	// Items is a batch of 1 to 1,000 documents of the same template and version.
	Items []BatchItem
	// Output of a batch: [OutputZip] (the default), [OutputMerged] or [OutputSeparate].
	Output  string
	Profile string
	Locale  string
	Seal    *Seal
	// Retention is how long the PDFs are kept ([RetentionNone] excepted); nil: the setting of the organization.
	Retention *Retention
	// CallbackURL is notified like a webhook when the job ends (job.completed, job.failed, job.lost).
	CallbackURL string
}

// ValidateRequest is a dry run: data checked against the contract of a version, without rendering.
type ValidateRequest struct {
	Template string
	Version  VersionRef
	Data     any
}

type fields map[string]any

func (f fields) set(key string, value string) {
	if value != "" {
		f[key] = value
	}
}

func documentFields(template string, version VersionRef, data any, sample, profile, locale string, seal *Seal) fields {
	f := fields{"template": template}
	if !version.IsZero() {
		f["version"] = version
	}
	if data != nil {
		f["data"] = data
	}
	f.set("sample", sample)
	f.set("profile", profile)
	f.set("locale", locale)
	if seal != nil {
		s := fields{}
		s.set("level", seal.Level)
		f["seal"] = s
	}
	return f
}

func (r RenderRequest) body() fields {
	f := documentFields(r.Template, r.Version, r.Data, r.Sample, r.Profile, r.Locale, r.Seal)
	if r.Retention != nil {
		f["retention"] = r.Retention.body()
	}
	return f
}

func (r JobRequest) body() fields {
	f := documentFields(r.Template, r.Version, r.Data, r.Sample, r.Profile, r.Locale, r.Seal)
	if r.Retention != nil {
		f["retention"] = r.Retention.body()
	}
	if len(r.Items) > 0 {
		items := make([]fields, len(r.Items))
		for i, item := range r.Items {
			items[i] = fields{}
			if item.Data != nil {
				items[i]["data"] = item.Data
			}
			items[i].set("sample", item.Sample)
			items[i].set("filename", item.Filename)
			if item.Metadata != nil {
				items[i]["metadata"] = item.Metadata
			}
		}
		f["items"] = items
	}
	f.set("output", r.Output)
	f.set("callbackUrl", r.CallbackURL)
	return f
}

func (r ValidateRequest) body() fields {
	return documentFields(r.Template, r.Version, r.Data, "", "", "", nil)
}
