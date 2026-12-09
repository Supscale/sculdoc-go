<picture>
	<source media="(prefers-color-scheme: light)" srcset="https://raw.githubusercontent.com/Supscale/sculdoc-go/main/.github/assets/banner-light.png">
	<img alt="Sculdoc Go SDK: PDF documents, exact at every render" src="https://raw.githubusercontent.com/Supscale/sculdoc-go/main/.github/assets/banner-dark.png">
</picture>

# Sculdoc Go SDK

[![Go Reference](https://pkg.go.dev/badge/github.com/Supscale/sculdoc-go.svg)](https://pkg.go.dev/github.com/Supscale/sculdoc-go)
![Go](https://img.shields.io/badge/go-1.23%2B-blue)
![Dependencies](https://img.shields.io/badge/dependencies-none-blue)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue)](https://github.com/Supscale/sculdoc-go/blob/main/LICENSE)
[![Docs](https://img.shields.io/badge/docs-sculdoc.com-7c3aed)](https://sculdoc.com/en/docs/integration)

The official Go client of the [Sculdoc](https://sculdoc.com) API: generate PDF documents from versioned templates,
one at a time or in batches, check data against the contract of a template version, send any PDF for signature with
Sculdoc Sign, and verify webhooks.

- **Streamed synchronous renders** and **asynchronous jobs** (batches as a ZIP archive or a merged PDF), polled with
  exponential backoff.
- **Typed errors**: one sentinel error per HTTP status (`errors.Is`), and the stable machine code of the API on
  every `*APIError`.
- **Data contracts**: validate data against a pinned template version, read its JSON Schema.
- **Webhook verification**: HMAC-SHA256, constant-time comparison, replay window.
- **PDF and Word imports**: turn an existing document into a template draft.
- **Sculdoc Sign**: send a render or any PDF for signature (anchors, verifications, presets), follow, remind, cancel,
  download the signed document and its evidence file, verify a signed PDF.
- `context.Context` on every call, `net/http` underneath, models generated from the OpenAPI document of the API
  (package `model`). No dependency outside the standard library.

## Why Sculdoc

- **Exact at every render.** The same template version and the same data give the same PDF, today and in ten years:
  the layout engine, the fonts and the assets are frozen with each version.
- **Versioned templates.** Every publication is an immutable version with its changelog. Your code pins the version it
  was tested with, and the data it sends is checked against the contract of that version (a JSON Schema).
- **Compliant documents.** PDF/A-2b for archiving, PDF/UA-1 for accessibility, Factur-X invoices, and an advanced
  electronic seal with a time stamp.
- **Sculdoc Sign.** Send any PDF for electronic signature, choose how each signer is verified, and keep the signed
  document with its evidence file.

Templates are designed in the Sculdoc editor (or written as code with the
[CLI](https://github.com/Supscale/sculdoc-cli)); this client renders them from your application.

## Contents

- [Why Sculdoc](#why-sculdoc)
- [Installation](#installation)
- [Quick start](#quick-start)
- [Authentication](#authentication)
- [Synchronous renders](#synchronous-renders)
- [Jobs and batches](#jobs-and-batches)
- [Retention](#retention)
- [Data contracts](#data-contracts)
- [Errors](#errors)
- [Retries and idempotency](#retries-and-idempotency)
- [Pagination](#pagination)
- [Webhooks](#webhooks)
- [PDF and Word imports](#pdf-and-word-imports)
- [Sculdoc Sign](#sculdoc-sign)
- [Reference](#reference)
- [Example](#example)
- [Versioning](#versioning)
- [Support](#support)
- [Security](#security)
- [License](#license)

## Installation

```bash
go get github.com/Supscale/sculdoc-go
```

It requires Go 1.23 or later, and has no dependency outside the standard library.

## Quick start

```go
package main

import (
	"context"
	"log"
	"os"

	sculdoc "github.com/Supscale/sculdoc-go"
)

func main() {
	client := sculdoc.New("https://sculdoc.com", os.Getenv("SCULDOC_API_KEY"))
	pdf, err := client.Render(context.Background(), sculdoc.RenderRequest{
		Template: "invoice",
		Version:  sculdoc.Pinned(3),
		Data:     map[string]any{"number": "INV-0042"},
	})
	if err != nil {
		log.Fatal(err)
	}
	if _, err := pdf.Save("invoice.pdf"); err != nil {
		log.Fatal(err)
	}
	log.Printf("render %s: %d page(s), sha256 %s", pdf.RenderID, pdf.Pages, pdf.SHA256)
}
```

## Authentication

Every call is authenticated with an **API key of your organization**, sent in the `x-api-key` header. Create keys in
the Sculdoc dashboard (Settings → API keys) and keep them out of your source code.

| Access | Allows |
|---|---|
| `render` | Read published templates and their contracts, render documents, run jobs, download documents |
| `publish` | Everything `render` allows, plus creating templates, saving drafts, uploading assets and fonts, publishing versions and importing PDFs |
| `sign` | Sculdoc Sign only: create, send and follow envelopes, download their documents and evidence files |

A key can also be limited to a folder of templates and to a list of IP ranges. The base URL is the origin of the API,
without the `/v1` prefix (the client adds it). The client is safe for concurrent use: create it once.

```go
client := sculdoc.New("https://sculdoc.com", os.Getenv("SCULDOC_API_KEY"),
	sculdoc.WithHTTPClient(&http.Client{Transport: instrumented}), // http.DefaultClient by default
	sculdoc.WithWarningHandler(func(w sculdoc.Warning) { logger.Warn(w.Message, "code", w.Code) }), // slog by default
)
```

Bound each call with its context (`context.WithTimeout`): a render is streamed, and `http.Client.Timeout` would also
cut the reading of the PDF.

## Synchronous renders

`Render` returns the PDF as a stream (`Body`, an `io.ReadCloser`), with what the API reported about it. Read it once
and close it, or call `Save(path)` or `Bytes()`, which close it.

```go
pdf, err := client.Render(ctx, sculdoc.RenderRequest{
	Template: "certificate",
	Version:  sculdoc.Pinned(1),
	Data:     data, // a map, or any struct encoding/json writes
	Profile:  sculdoc.ProfileArchive,
	Locale:   "en",
}, sculdoc.WithIdempotencyKey("certificate-"+number))
if err != nil {
	return err
}
defer pdf.Close()
w.Header().Set("Content-Type", "application/pdf")
_, err = io.Copy(w, pdf.Body) // streamed to the HTTP response
```

| Field | Description |
|---|---|
| `RenderID` | Id of the render and of the stored document: `GetDocument(ctx, RenderID)` returns a signed URL later |
| `Retention` | Retention applied to the document: `organization`, `legal`, `days`, `until_download` or `none` |
| `Version` | Version that was rendered |
| `Pages`, `SHA256` | Page count and SHA-256 digest of the PDF |
| `Warnings` | Warnings of the API (also passed to the warning handler) |

**Pin the version in production.** A template version is immutable: a pinned caller always gets the same layout and
the same data contract. `sculdoc.Latest` is accepted with the warning `version.latest`, and refused with
`422 version.unpinned` when your organization requires pinned versions.

Output profiles: `ProfileStandard` (default), `ProfileArchive` (PDF/A) and `ProfileAccessible` (PDF/UA).
`Seal: &sculdoc.Seal{Level: "b-t"}` applies the advanced electronic seal of the organization (PAdES) when its plan
includes it.

## Jobs and batches

Large documents and batches go through asynchronous jobs. `RunJob` submits a job and waits for it to end; the output
of a batch is a ZIP archive (`OutputZip`, the default), one merged PDF (`OutputMerged`) or separate documents only
(`OutputSeparate`).

```go
job, err := client.RunJob(ctx, sculdoc.JobRequest{
	Template: "certificate",
	Version:  sculdoc.Pinned(1),
	Items: []sculdoc.BatchItem{
		{Data: first, Filename: "CE-0042.pdf"},
		{Data: second, Filename: "CE-0043.pdf"},
	},
	Output: sculdoc.OutputZip,
}, sculdoc.WaitOptions{Timeout: 5 * time.Minute}, sculdoc.WithIdempotencyKey("certificates-2026-11-18"))
if err != nil {
	return err
}
archive, err := client.JobOutput(ctx, job.Id) // Url, ExpiresAt, ContentType, Sha256, Size
```

- `SubmitJob` returns at once; `WaitForJob` polls with exponential backoff (500 ms, doubled up to 15 s, for 10 minutes
  at most by default, or until the context ends) and returns the succeeded job, or a `*JobFailedError` (`Job.Error`
  tells why) or a `*JobTimeoutError` (the job goes on).
- Rather than polling, set `CallbackURL` in the request, or subscribe to the `job.completed` webhook.
- `JobItems(ctx, id, sculdoc.JobItemsQuery{Status: "failed", Limit: 100, Cursor: cursor})` lists the documents of a
  batch, page by page.

## Retention

By default, a document is kept as long as the setting of your organization says. `Retention` chooses otherwise for
one render (`RenderRequest`) or one job (`JobRequest`):

| `Retention` | The PDF |
|---|---|
| `sculdoc.RetentionDays(30)` | Kept that many days, at most what your plan keeps (`422 retention.exceeds_plan`) |
| `sculdoc.RetentionUntilDownload()` | Deleted after its first download, 24 hours at the latest; a synchronous PDF response is that download |
| `sculdoc.RetentionNone()` | Handed back in the response, never stored: synchronous renders only (`422 retention.async_none` for jobs) |

```go
pdf, err := client.Render(ctx, sculdoc.RenderRequest{
	Template:  "payslip",
	Version:   sculdoc.Pinned(2),
	Data:      data,
	Retention: sculdoc.RetentionNone(),
})
if err != nil {
	return err
}
_, err = pdf.Save("payslip.pdf") // pdf.Retention is "none": Sculdoc does not keep it
```

A document not kept is an `*APIError` matching `ErrGone`, with the code `document.not_retained` and its `Render`: on
`GetDocument`, on the replay of the idempotency key of a render `none`, and after the single download of an
`until_download` document. Sculdoc always keeps the journal of the render, its manifest and the SHA-256 of the PDF. A
template under legal hold refuses any retention (`422 retention.legal_hold`), and an organization may disallow a mode
(`422 retention.mode_not_allowed`).

## Data contracts

Every published version has a data contract: a JSON Schema 2020-12 derived from the template. Data is validated
against it on every render; `Validate` runs the same check without rendering.

```go
report, err := client.Validate(ctx, sculdoc.ValidateRequest{Template: "certificate", Version: sculdoc.Pinned(1), Data: data})
if err == nil && !report.Valid {
	for _, issue := range report.Issues {
		log.Printf("%s: %s", issue.Path, issue.Message)
	}
}

schema, err := client.Schema(ctx, "certificate", sculdoc.Pinned(1)) // JSON Schema of the data
```

## Errors

Every non-2xx answer is an `*sculdoc.APIError`. It carries the HTTP `Status`, the stable machine `Code` (for example
`data.invalid` or `quota.key_renders_per_minute`), an English `Message` meant for logs, the validation `Issues` (each
with a JSON `Path`) and the `RequestID` to quote to support. `errors.Is` matches it against the sentinel of its
status:

| Sentinel | Status | Typical codes |
|---|---|---|
| `ErrBadRequest` | 400 | `bad_request` (malformed body or parameters) |
| `ErrAuthentication` | 401 | `unauthorized` (missing or revoked key) |
| `ErrPermissionDenied` | 403 | `forbidden` (key access or folder scope), `api_key.ip_not_allowed`, `plan.feature_required` |
| `ErrNotFound` | 404 | `not_found` (template, version, render or job unknown in the organization) |
| `ErrConflict` | 409 | `idempotency.mismatch` (key reused with another request) |
| `ErrGone` | 410 | `version.archived`, `document.expired` (deleted by the retention policy), `document.not_retained` (`Render` gives the render and its manifest) |
| `ErrValidation` | 422 | `data.invalid` (data refused by the contract), `version.unpinned`, `render.limits` |
| `ErrRateLimit` | 429 | `quota.*`; `RetryAfter` gives the seconds to wait |
| — | other | `unavailable` (503: retry later) |

```go
_, err := client.Render(ctx, request)
var apiErr *sculdoc.APIError
switch {
case errors.Is(err, sculdoc.ErrValidation) && errors.As(err, &apiErr):
	for _, issue := range apiErr.Issues {
		log.Printf("%s: %s", issue.Path, issue.Message)
	}
case errors.Is(err, sculdoc.ErrRateLimit) && errors.As(err, &apiErr):
	log.Printf("rate limited: retry in %d s", apiErr.RetryAfter)
case errors.As(err, &apiErr):
	log.Printf("%d %s (request %s)", apiErr.Status, apiErr.Code, apiErr.RequestID)
case err != nil:
	return err // network error, context canceled…
}
```

`*JobFailedError`, `*JobTimeoutError`, `*ImportFailedError` and `*ImportTimeoutError` come with the waits;
`VerifyWebhook` returns errors matching `ErrWebhookSignature`. The complete catalogue of codes is in the
[API reference](https://sculdoc.com/en/docs/api).

## Retries and idempotency

The client never retries on its own. Retry on `ErrRateLimit` (after `RetryAfter` seconds) and on `503 unavailable`;
do not retry other 4xx errors. Send an idempotency key (`WithIdempotencyKey`) with renders and jobs: a replay within
24 hours returns the first result instead of rendering again, and the same key with a different request is an
`ErrConflict`.

```go
func withRetry[T any](ctx context.Context, attempts int, call func() (T, error)) (T, error) {
	for n := 1; ; n++ {
		result, err := call()
		var apiErr *sculdoc.APIError
		if err == nil || !errors.As(err, &apiErr) || (apiErr.Status != 429 && apiErr.Status != 503) || n == attempts {
			return result, err
		}
		wait := time.Duration(1<<n) * time.Second
		if apiErr.RetryAfter > 0 {
			wait = time.Duration(apiErr.RetryAfter) * time.Second
		}
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(wait):
		}
	}
}

pdf, err := withRetry(ctx, 3, func() (*sculdoc.RenderedPDF, error) {
	return client.Render(ctx, request, sculdoc.WithIdempotencyKey("INV-0042"))
})
```

## Pagination

Lists that can grow return one page and a `NextCursor`, unset on the last page:

```go
cursor := ""
for {
	page, err := client.JobItems(ctx, job.Id, sculdoc.JobItemsQuery{Status: "failed", Limit: 100, Cursor: cursor})
	if err != nil {
		return err
	}
	for _, item := range page.Items {
		log.Printf("%d: %v", item.Index, item.Error.Get())
	}
	next := page.NextCursor.Get()
	if next == nil {
		break
	}
	cursor = *next
}
```

## Webhooks

Webhook deliveries and job callbacks are signed with HMAC-SHA256 over `<timestamp>.<raw body>`, in the
`X-Sculdoc-Signature` header (`t=<unix seconds>,v1=<hex>`). Verify the **raw** body, before parsing it:

```go
http.HandleFunc("POST /webhooks/sculdoc", func(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
		return
	}
	event, err := sculdoc.VerifyWebhook(os.Getenv("SCULDOC_WEBHOOK_SECRET"), r.Header.Get(sculdoc.SignatureHeader), body, sculdoc.VerifyOptions{})
	if err != nil {
		http.Error(w, "invalid signature", http.StatusBadRequest)
		return
	}
	if !alreadyProcessed(event.ID) { // deliveries may be retried: dedupe on the id
		handle(event.Type, event.Data) // Data: the json.RawMessage of the payload
	}
	w.WriteHeader(http.StatusOK)
})
```

The secret is the `whsec_…` secret of the subscription, or the callback secret of the organization for the
`callbackUrl` of a job. Timestamps more than 5 minutes away are refused (`VerifyOptions.Tolerance`). Event types:
`job.completed`, `job.failed`, `job.lost`, `version.published`, `version.deprecated`, `import.completed`,
`import.failed`, `library.version.published`, `conformance.failed`; Sculdoc Sign: `envelope.sent`, `envelope.viewed`,
`recipient.signed`, `recipient.declined`, `envelope.completed`, `envelope.expired`, `envelope.canceled`; seal mandates:
`seal_mandate.activated`, `seal_mandate.canceled`, `seal_mandate.revoked`, `seal_mandate.expired` (constants
`EventJobCompleted`, `EventEnvelopeCompleted`, `EventSealMandateActivated`…). `IsSignEvent(event)` tells an event of
Sculdoc Sign, whose `Data` decodes into a `SignWebhookData`: `EnvelopeID`, `Title`, `Status`, and the recipient
(`RecipientID`, `Email`), the `Reason` or the digests (`FinalSHA256`, `ProofSHA256`).

```go
if sculdoc.IsSignEvent(event) {
	var data sculdoc.SignWebhookData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return err
	}
	if event.Type == sculdoc.EventEnvelopeCompleted {
		archive(data.EnvelopeID, data.FinalSHA256)
	}
}
```

## PDF and Word imports

An import turns an existing PDF or Word document into a new template whose draft reproduces the document, with the
variable candidates to review in the editor (API key with `publish` access).

```go
file, err := os.ReadFile("invoice.pdf")
if err != nil {
	return err
}
imp, err := client.Imports.Run(ctx, file, sculdoc.ImportOptions{FileName: "invoice.pdf", FolderID: folderID}, sculdoc.WaitOptions{})
if err != nil {
	return err
}
candidates, err := client.Imports.Candidates(ctx, imp.Id, "suspect")
```

The document (50 MB at most) is uploaded straight to the storage through a signed URL, never with the API key.
Options: `Mode` (`flow` by default, `zones` or `background`), `Profile`, `TemplateName`, `FolderID`, `TemplateID` (a
new draft of an existing template), `OCR`, `LLM`, and `Clusters` for batches of 2 to 50 exemplars of one model
(`Imports.CreateBatch`, `Imports.RunBatch`). `Imports.Wait` returns an `*ImportFailedError` or an
`*ImportTimeoutError`.

## Sculdoc Sign

Sculdoc Sign sends a PDF to recipients who sign it through the link e-mailed to them; the last signature seals the
final document with its evidence file. The calls need an API key with `sign` access (it sees the envelopes only):
render with a `render` key, then send with a `sign` key.

```go
signer := sculdoc.New("https://sculdoc.com", os.Getenv("SCULDOC_SIGN_KEY"))

// generate, then have it signed: the stored PDF of a render, sent as it is
envelope, err := signer.Sign.FromRender(ctx, pdf.RenderID, sculdoc.SignEnvelopeOptions{
	Title:        "Contract INV-0042",
	DocumentType: "service-agreement",
	Recipients: []sculdoc.SignRecipientInput{{
		Key: model.PtrString("client"), Name: "Ada Lovelace", Email: "ada@example.com",
		Preset: model.SIGNPRESET_REINFORCED.Ptr(), Phone: *model.NewNullableString(model.PtrString("+33612345678")),
	}},
	Send: true,
})

// any PDF, uploaded as multipart: the anchors {{sign:client}} of its text place the fields of the recipient `client`
file, err := os.ReadFile("agreement.pdf")
keepDocuments := false // keep the evidence only, once the envelope is closed
draft, err := signer.Sign.Create(ctx, file, "agreement.pdf", sculdoc.SignEnvelopeOptions{
	Title: "Service agreement",
	Recipients: []sculdoc.SignRecipientInput{{
		Key: model.PtrString("client"), Name: "Ada Lovelace", Email: "ada@example.com",
		Verifications: []model.SignVerificationKind{model.SIGNVERIFICATIONKIND_EMAIL_LINK, model.SIGNVERIFICATIONKIND_EMAIL_CODE},
	}},
	KeepDocuments: &keepDocuments,
})
_, err = signer.Sign.Send(ctx, draft.Id)
```

`model` is the package `github.com/Supscale/sculdoc-go/model`. The fields of `SignEnvelopeOptions` left at their zero
value are not sent, and the API applies its defaults (parallel order, French, 30 days, reminders, a page of
signatures, the documents kept, a draft); `KeepDocuments` is a pointer and `ReminderDays` sends an empty list when it
is empty but not nil (no reminder).

- **Recipients**: `Name`, `Email`, `Role` (`signer`, `approver`, `cc`), `RoutingOrder` (with `SigningOrder:
  "sequential"`), and what Sculdoc checks before their signature: `Verifications` (`email_link`, `email_code`,
  `sms_code`) or a `Preset` (`simple`, `reinforced`: link and code by SMS to `Phone`). The level is deduced from them;
  `Sign.Guide(ctx)` gives the recommended and minimum level of each `DocumentType` (an envelope under the minimum is
  refused unless `LevelAcknowledged`).
- **Fields**: anchors in the text of the PDF (`{{sign:<key>}}`, `{{sign:<key>:initials}}`, `:date`, `:name`, with an
  optional size `:60x20` in mm), signature fields already in the PDF or coordinates (`Fields`), or `Sign.SetFields` on
  a draft; a page of signatures is added for the signers no field places (`SignaturePage`).
- **Follow-up**: `Sign.Get` (journal and check of its chain), `Sign.List` (`SignListQuery`: `Status`, `Q`, `From`,
  `To`, `Limit`, `Cursor`), `Sign.Overview`, `Sign.Remind`, `Sign.Reassign` (correct an address), `Sign.UnblockOTP`,
  `Sign.SigningURL` (a one-hour link for a recipient your application identified), `Sign.Cancel`, `Sign.Duplicate`,
  `Sign.Delete` (a draft).
- **Documents** (bytes): `Sign.Document(ctx, id, sculdoc.SignDocumentFinal)` (or `SignDocumentPrepared`,
  `SignDocumentOriginal`), `Sign.Proof(ctx, id)` (the evidence file), `Sign.Page(ctx, id, page, width)` (PNG of a
  page), `Sign.Appearance(ctx, id, recipientID)`.
- **Verification**: `Sign.Verify(ctx, pdf, fileName)` checks every signature of a PDF and finds its envelope;
  `Sign.VerifyDigest(ctx, envelopeID, sha256)` asks whether an envelope recorded a document of this SHA-256. Public:
  any key, or none, may call it.

Errors of Sign are the typed errors above with a `sign.*` code, e.g. `ErrConflict` `sign.not_draft` when sending an
envelope already sent, `ErrValidation` `sign.level_below_minimum`.

## Reference

| Method | Description |
|---|---|
| `Render(ctx, request, options…)` | Synchronous render, PDF streamed (`*RenderedPDF`) |
| `GetRender(ctx, id)` | Details of a render |
| `GetDocument(ctx, id)` | Signed URL of a stored PDF (a render, or an item of a batch) |
| `SubmitJob(ctx, request, options…)` | Submit an asynchronous job (one document or a batch) |
| `GetJob(ctx, id)` | Status of a job |
| `WaitForJob(ctx, id, wait)` | Poll until the job ends |
| `RunJob(ctx, request, wait, options…)` | `SubmitJob`, then `WaitForJob` |
| `JobItems(ctx, id, query)` | Documents of a batch, paginated |
| `JobOutput(ctx, id)` | Signed URL of the ZIP archive or merged PDF of a batch |
| `Validate(ctx, request)` | Check data against the contract of a version, without rendering |
| `Templates(ctx, folderID)` | Templates of the organization, or of one folder |
| `Versions(ctx, template)` | Versions of a template |
| `GetVersion(ctx, template, version)` | One version (`Pinned(n)`, `Latest` or `Draft`) |
| `Schema(ctx, template, version)` | JSON Schema of the data of a version |
| `Imports.Create`, `CreateBatch`, `FromAsset`, `Get`, `List`, `Candidates`, `Wait`, `Run`, `RunBatch` | PDF and Word imports |
| `Sign.Create`, `FromRender`, `Get`, `List`, `Send`, `SetFields`, `Page`, `Remind`, `Reassign`, `UnblockOTP`, `Duplicate`, `Overview`, `SigningURL`, `Cancel`, `Delete`, `Document`, `Proof`, `Appearance`, `Guide`, `Verify`, `VerifyDigest` | Sculdoc Sign |
| `Call(ctx, method, path, body, options…)`, `CallJSON(ctx, method, path, body, out, options…)` | Any other operation of the API, with typed errors |
| `VerifyWebhook(secret, signature, body, options)` | Verify a webhook delivery and return its event |

The models of every operation are in the package `github.com/Supscale/sculdoc-go/model`; `CallJSON` decodes into any
of them.

## Example

`examples/render-certificate`, shipped in this module, validates data, renders a pinned version, runs a batch and
handles a typed error. `examples/send-for-signature` sends a render for signature by its id, uploads a PDF whose
anchors place the fields, sends it, hands a signing URL to a recipient, verifies a PDF and cancels. They run against
any Sculdoc API:

```bash
SCULDOC_API_KEY=sk_… SCULDOC_TEMPLATE=certificate SCULDOC_VERSION=1 SCULDOC_DATA=data.json \
	go run github.com/Supscale/sculdoc-go/examples/render-certificate@latest
SCULDOC_API_KEY=sk_… SCULDOC_SIGN_KEY=sk_… SCULDOC_TEMPLATE=certificate SCULDOC_VERSION=1 SCULDOC_DATA=data.json \
	SCULDOC_SIGN_PDF=agreement.pdf go run github.com/Supscale/sculdoc-go/examples/send-for-signature@latest
```

## Versioning

The official clients (TypeScript, Python, Java, .NET, PHP and Go) share one version number and are released together,
following [Semantic Versioning](https://semver.org): a minor version adds operations of the API, and only a major
version removes or changes one. They call version 1 of the API (`/v1`), whose changes are only additions: a client
keeps working when the API evolves. Each release is described in
[CHANGELOG.md](https://github.com/Supscale/sculdoc-go/blob/main/CHANGELOG.md).

## Support

- [Integration guide](https://sculdoc.com/en/docs/integration) · [Webhooks](https://sculdoc.com/en/docs/webhooks)
- [Sculdoc Sign](https://sculdoc.com/en/docs/sign) · [Levels of signature](https://sculdoc.com/en/docs/sign-levels)
- [API reference](https://sculdoc.com/en/docs/api)
- Questions and bug reports: [issues of this repository](https://github.com/Supscale/sculdoc-go/issues), or
  [contact@supscale.com](mailto:contact@supscale.com).

## Security

Please do not report a vulnerability in a public issue: follow
[SECURITY.md](https://github.com/Supscale/sculdoc-go/blob/main/SECURITY.md).

## License

[Apache-2.0](https://github.com/Supscale/sculdoc-go/blob/main/LICENSE). Copyright 2026 Supscale.
