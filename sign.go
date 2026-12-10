package sculdoc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"

	"github.com/Supscale/sculdoc-go/model"
)

// Models of Sculdoc Sign, generated from the OpenAPI document of the API (package model).
type (
	// SignEnvelope is an envelope of Sculdoc Sign: a PDF sent for signature, its recipients and its state.
	SignEnvelope = model.SignEnvelope
	// SignEnvelopePlaced is an envelope with its fields and what was read of its document (page sizes, fields of the
	// PDF, anchors, warnings).
	SignEnvelopePlaced = model.SignEnvelopePlaced
	// SignEnvelopeDetail is an envelope with its fields, its chained journal (Events) and the check of its Chain.
	SignEnvelopeDetail = model.SignEnvelopeDetail
	// SignEnvelopeList is one page of envelopes, and NextCursor (unset on the last page).
	SignEnvelopeList = model.ListSignEnvelopes200Response
	// SignOverview is the envelopes of the organization at a glance: drafts, awaiting signatures, closed this month.
	SignOverview = model.SignOverview
	// SignGuide is the guide of the levels: types of documents, their recommended and minimum levels, the signature
	// policy.
	SignGuide = model.SignGuide
	// SignVerification is what the public verification read of a PDF: each signature, the Verdict (`valid`,
	// `modified`, `invalid`, `unsigned`), the PAdES level and the Record of Sculdoc Sign (the envelope whose document
	// it is).
	SignVerification = model.SignVerification
	// SignSigningURL is a signing URL of a recipient and the time it expires.
	SignSigningURL = model.SignRecipientUrl
	// SignRecipientInput is a recipient given at the creation: Name, Email, Key (its name in the anchors), Role
	// (`signer`, `approver`, `cc`), RoutingOrder, and what Sculdoc checks before their signature (Verifications or a
	// Preset), from which the level is deduced. Unset pointers are not sent.
	SignRecipientInput = model.SignRecipientInput
	// SignFieldInput is a field given at the creation: a signature field of the PDF by its name
	// (SignFieldInputAnyOf), or coordinates (SignFieldInputAnyOf1: Page from 0, X and Y of its bottom left corner from
	// the bottom left of the page, W, H, Unit `pt` or `mm`).
	SignFieldInput = model.SignFieldInput
	// SignFieldsUpdate is the fields of a draft placed by hand ([SignService.SetFields]): rectangles in points from the
	// bottom left of the page, or fields of the PDF by name, which replace all its fields.
	SignFieldsUpdate = model.SignFieldsUpdate
	// SignEnvelopeUpdate is the terms of a draft changed before it is sent ([SignService.Update]).
	SignEnvelopeUpdate = model.SignEnvelopeUpdate
	// SignRecipientUpdate is a recipient of a changed draft: Id keeps one of its recipients with its fields.
	SignRecipientUpdate = model.SignRecipientUpdate
)

// States of an envelope ([SignListQuery.Status]).
const (
	SignStatusDraft     = "draft"     // being prepared, the only state that changes
	SignStatusSent      = "sent"      // out for signature
	SignStatusCompleted = "completed" // every signer signed, the final document sealed
	SignStatusDeclined  = "declined"  // a recipient refused
	SignStatusExpired   = "expired"
	SignStatusCanceled  = "canceled"
)

// Versions of the PDF of an envelope ([SignService.Document]).
const (
	SignDocumentFinal    = "final"    // sealed, evidence file attached, once the envelope is completed
	SignDocumentPrepared = "prepared" // the document the recipients sign: page of signatures added, anchors masked
	SignDocumentCurrent  = "current"  // the document as it stands, with the signatures applied so far
	SignDocumentOriginal = "original" // the PDF as it was given
)

// SignService is Sculdoc Sign: any PDF (or a render of the organization) sent to recipients who sign it through the
// link e-mailed to them; the last signature seals the final document with its evidence file (events `envelope.*`,
// `recipient.*`). It requires an API key with `sign` access, except [SignService.Verify] and
// [SignService.VerifyDigest], which are public.
type SignService struct {
	c *Client
}

// SignEnvelopeOptions are the terms of an envelope, without its document. Zero values are not sent: the API applies
// its defaults (parallel order, French, 30 days, reminders 2 and 5 days after the invitation, a page of signatures for
// the signers no field places, no confirmation of a level under the minimum of DocumentType, the documents kept, a
// draft).
type SignEnvelopeOptions struct {
	// Title of the envelope (required), in the e-mails and the evidence file.
	Title string
	// Message is shown to the recipients as plain text (links removed).
	Message string
	// SigningOrder is `parallel` (every signer invited at once) or `sequential` (by increasing RoutingOrder).
	SigningOrder string
	// Locale is the language of the e-mails, the signing page and the evidence file: `fr` or `en`.
	Locale string
	// ExpiresInDays is the number of days the envelope stays open once sent (1 to 90).
	ExpiresInDays int
	// ReminderDays are the days after their invitation when the recipients who have not signed are reminded; nil: the
	// default of the API, an empty non-nil slice: no reminder.
	ReminderDays []int
	// Recipients of the envelope (1 to 20).
	Recipients []SignRecipientInput
	// Fields placed by the call; the anchors of the document and the fields of a template come first for a recipient.
	Fields []SignFieldInput
	// Anchors are the options of the anchors of the text (`{{sign:client}}`): Hide (true by default) paints over them
	// in the document to sign.
	Anchors *model.SignEnvelopeCreateAnchors
	// SignaturePage is `auto` (a page of signatures for the signers no field places), `always` or `never`.
	SignaturePage string
	// DocumentType is a type of document of the guide ([SignService.Guide]), e.g. `service-agreement`: an envelope
	// under the minimum level of its type is refused unless LevelAcknowledged.
	DocumentType string
	// DocumentCountry is the country whose rules apply to DocumentType (ISO 3166-1 alpha-2).
	DocumentCountry string
	// LevelAcknowledged confirms a level under the minimum of DocumentType.
	LevelAcknowledged bool
	// KeepDocuments set to false keeps the evidence only once the envelope is closed; nil: the documents are kept.
	KeepDocuments *bool
	// Send sends the envelope at once instead of creating a draft.
	Send bool
}

// body is the JSON of the options, without the fields left unset (never renderId nor document).
func (o SignEnvelopeOptions) body() fields {
	f := fields{"title": o.Title, "recipients": o.Recipients}
	if o.Recipients == nil {
		f["recipients"] = []SignRecipientInput{}
	}
	f.set("message", o.Message)
	f.set("signingOrder", o.SigningOrder)
	f.set("locale", o.Locale)
	if o.ExpiresInDays > 0 {
		f["expiresInDays"] = o.ExpiresInDays
	}
	if o.ReminderDays != nil {
		f["reminderDays"] = o.ReminderDays
	}
	if o.Fields != nil {
		f["fields"] = o.Fields
	}
	if o.Anchors != nil {
		f["anchors"] = o.Anchors
	}
	f.set("signaturePage", o.SignaturePage)
	f.set("documentType", o.DocumentType)
	f.set("documentCountry", o.DocumentCountry)
	if o.LevelAcknowledged {
		f["levelAcknowledged"] = true
	}
	if o.KeepDocuments != nil {
		f["keepDocuments"] = *o.KeepDocuments
	}
	if o.Send {
		f["send"] = true
	}
	return f
}

// SignListQuery filters and paginates the envelopes; empty fields are not sent.
type SignListQuery struct {
	// Status keeps the envelopes in this state only ([SignStatusDraft]…).
	Status string
	// Q keeps the envelopes whose title, or the name or e-mail of a recipient, contains it (case-insensitive).
	Q string
	// From keeps the envelopes created on or after this day (YYYY-MM-DD, UTC).
	From string
	// To keeps the envelopes created on or before this day (YYYY-MM-DD, UTC).
	To string
	// Limit is the size of the page (50 by default, 200 at most).
	Limit int
	// Cursor is the NextCursor of the previous page.
	Cursor string
}

// envelopePath is the path of an envelope, followed by the given suffix.
func envelopePath(id, suffix string) string {
	return "/sign/envelopes/" + segment(id) + suffix
}

// recipientPath is the path of a recipient of an envelope, followed by the given suffix.
func recipientPath(id, recipientID, suffix string) string {
	return envelopePath(id, "/recipients/"+segment(recipientID)+suffix)
}

// quoteEscaper escapes a value of a quoted parameter of a header, as mime/multipart does.
var quoteEscaper = strings.NewReplacer("\\", "\\\\", `"`, "\\\"")

// pdfForm encodes a multipart/form-data body: the given text parts, then the PDF in the file part `document`.
func pdfForm(pdf []byte, fileName string, parts map[string]string) (*bytes.Buffer, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for name, value := range parts {
		if err := w.WriteField(name, value); err != nil {
			return nil, "", err
		}
	}
	header := textproto.MIMEHeader{}
	// multipart.FileContentDisposition needs Go 1.25: the same escaping of the quotes, by hand
	header.Set("Content-Disposition", `form-data; name="document"; filename="`+quoteEscaper.Replace(fileName)+`"`)
	header.Set("Content-Type", "application/pdf")
	part, err := w.CreatePart(header)
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(pdf); err != nil {
		return nil, "", err
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return &buf, w.FormDataContentType(), nil
}

// postForm posts a PDF as multipart/form-data and decodes the JSON answer into a new T.
func postForm[T any](ctx context.Context, c *Client, path string, pdf []byte, fileName string, parts map[string]string) (*T, error) {
	body, contentType, err := pdfForm(pdf, fileName, parts)
	if err != nil {
		return nil, fmt.Errorf("sculdoc: encoding the multipart body: %w", err)
	}
	res, err := c.do(ctx, http.MethodPost, path, contentType, body)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out T
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("sculdoc: decoding the answer of POST %s: %w", path, err)
	}
	return &out, nil
}

// download reads the whole binary answer of a GET (a PDF or a PNG).
func (s *SignService) download(ctx context.Context, path, accept string) ([]byte, error) {
	res, err := s.c.Call(ctx, http.MethodGet, path, nil, WithAccept(accept))
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return io.ReadAll(res.Body)
}

// Create uploads a PDF (25 MB at most, as multipart/form-data) with the terms of its envelope; a draft unless
// o.Send. The anchors of its text (`{{sign:client}}`, `{{sign:client:initials}}`) place the fields of each recipient
// by its Key.
func (s *SignService) Create(ctx context.Context, pdf []byte, fileName string, o SignEnvelopeOptions) (*SignEnvelopePlaced, error) {
	envelope, err := json.Marshal(o.body())
	if err != nil {
		return nil, fmt.Errorf("sculdoc: encoding the envelope: %w", err)
	}
	if fileName == "" {
		fileName = "document.pdf"
	}
	return postForm[SignEnvelopePlaced](ctx, s.c, "/sign/envelopes", pdf, fileName, map[string]string{"envelope": string(envelope)})
}

// FromRender sends the stored PDF of a render of the organization for signature, as it is.
func (s *SignService) FromRender(ctx context.Context, renderID string, o SignEnvelopeOptions) (*SignEnvelopePlaced, error) {
	f := o.body()
	f["renderId"] = renderID
	return callJSON[SignEnvelopePlaced](ctx, s.c, http.MethodPost, "/sign/envelopes", f)
}

// Get returns an envelope with its fields, its journal and the check of its chain.
func (s *SignService) Get(ctx context.Context, id string) (*SignEnvelopeDetail, error) {
	return callJSON[SignEnvelopeDetail](ctx, s.c, http.MethodGet, envelopePath(id, ""), nil)
}

// List returns one page of envelopes; pass NextCursor as Cursor for the next one.
func (s *SignService) List(ctx context.Context, q SignListQuery) (*SignEnvelopeList, error) {
	values := map[string]string{"status": q.Status, "q": q.Q, "from": q.From, "to": q.To, "cursor": q.Cursor}
	if q.Limit > 0 {
		values["limit"] = strconv.Itoa(q.Limit)
	}
	return callJSON[SignEnvelopeList](ctx, s.c, http.MethodGet, "/sign/envelopes"+query(values), nil)
}

// Send sends a draft to its recipients.
func (s *SignService) Send(ctx context.Context, id string) (*SignEnvelope, error) {
	return callJSON[SignEnvelope](ctx, s.c, http.MethodPost, envelopePath(id, "/send"), nil)
}

// Update changes a draft before it is sent: its terms and, when given, the whole list of its recipients (a recipient
// kept by its Id keeps its fields). A sent envelope never changes (409 sign.not_draft).
func (s *SignService) Update(ctx context.Context, id string, body SignEnvelopeUpdate) (*SignEnvelopePlaced, error) {
	return callJSON[SignEnvelopePlaced](ctx, s.c, http.MethodPatch, envelopePath(id, ""), body)
}

// SetFields places the fields of a draft; they replace all its fields.
func (s *SignService) SetFields(ctx context.Context, id string, body SignFieldsUpdate) (*SignEnvelopePlaced, error) {
	return callJSON[SignEnvelopePlaced](ctx, s.c, http.MethodPut, envelopePath(id, "/fields"), body)
}

// Page returns a page of the original document (from 0) as a PNG, 600, 1000 or 1600 pixels wide (1000 when width is
// 0).
func (s *SignService) Page(ctx context.Context, id string, page, width int) ([]byte, error) {
	if width <= 0 {
		width = 1000
	}
	return s.download(ctx, envelopePath(id, "/pages/"+strconv.Itoa(page)+"?width="+strconv.Itoa(width)), "image/png")
}

// Remind reminds the given recipients, or every recipient awaited when none is given, and returns how many were
// reminded; besides, the API reminds them on the days of ReminderDays.
func (s *SignService) Remind(ctx context.Context, id string, recipientIDs ...string) (int, error) {
	var body any
	if len(recipientIDs) > 0 {
		body = fields{"recipientIds": recipientIDs}
	}
	out, err := callJSON[model.RemindSignEnvelope200Response](ctx, s.c, http.MethodPost, envelopePath(id, "/remind"), body)
	if err != nil {
		return 0, err
	}
	return int(out.Reminded), nil
}

// Reassign corrects the address (and the name, unless empty) of a recipient who has not signed: a new link is sent,
// the former one revoked.
func (s *SignService) Reassign(ctx context.Context, id, recipientID, email, name string) (*SignEnvelope, error) {
	body := fields{"email": email}
	body.set("name", name)
	return callJSON[SignEnvelope](ctx, s.c, http.MethodPost, recipientPath(id, recipientID, "/reassign"), body)
}

// UnblockOTP unblocks a recipient blocked by wrong one-time codes (check their number with them first): the wrong
// codes before no longer count.
func (s *SignService) UnblockOTP(ctx context.Context, id, recipientID string) (*SignEnvelope, error) {
	return callJSON[SignEnvelope](ctx, s.c, http.MethodPost, recipientPath(id, recipientID, "/otp/unblock"), nil)
}

// Duplicate creates a new draft with the document, the terms and the recipients of an envelope.
func (s *SignService) Duplicate(ctx context.Context, id string) (*SignEnvelope, error) {
	return callJSON[SignEnvelope](ctx, s.c, http.MethodPost, envelopePath(id, "/duplicate"), nil)
}

// Overview returns the envelopes of the organization at a glance.
func (s *SignService) Overview(ctx context.Context) (*SignOverview, error) {
	return callJSON[SignOverview](ctx, s.c, http.MethodGet, "/sign/overview", nil)
}

// SigningURL returns a signing URL (valid one hour) for a recipient your application identified itself: open it in
// a new window or a web view (the page refuses to be framed); the evidence file says so (`sender-app`).
func (s *SignService) SigningURL(ctx context.Context, id, recipientID string) (*SignSigningURL, error) {
	return callJSON[SignSigningURL](ctx, s.c, http.MethodPost, recipientPath(id, recipientID, "/signing-url"), nil)
}

// Cancel cancels an envelope, with a reason told to the recipients (none when empty).
func (s *SignService) Cancel(ctx context.Context, id, reason string) (*SignEnvelope, error) {
	body := fields{"reason": nil}
	if reason != "" {
		body["reason"] = reason
	}
	return callJSON[SignEnvelope](ctx, s.c, http.MethodPost, envelopePath(id, "/cancel"), body)
}

// Delete deletes a draft; a sent envelope is kept (cancel it).
func (s *SignService) Delete(ctx context.Context, id string) error {
	return s.c.CallJSON(ctx, http.MethodDelete, envelopePath(id, ""), nil, nil)
}

// Document returns a PDF of an envelope: [SignDocumentFinal] (the default when version is empty),
// [SignDocumentCurrent], [SignDocumentPrepared] or [SignDocumentOriginal].
func (s *SignService) Document(ctx context.Context, id, version string) ([]byte, error) {
	if version == "" {
		version = SignDocumentFinal
	}
	return s.download(ctx, envelopePath(id, "/document"+query(map[string]string{"version": version})), "application/pdf")
}

// Proof returns the evidence file of an envelope (PDF).
func (s *SignService) Proof(ctx context.Context, id string) ([]byte, error) {
	return s.download(ctx, envelopePath(id, "/proof"), "application/pdf")
}

// Appearance returns the image of the signature a recipient drew, typed or imported (PNG), once they signed.
func (s *SignService) Appearance(ctx context.Context, id, recipientID string) ([]byte, error) {
	return s.download(ctx, recipientPath(id, recipientID, "/appearance"), "image/png")
}

// Guide returns the guide « which level for which document » (public): each type of document with its recommended
// and minimum levels.
func (s *SignService) Guide(ctx context.Context) (*SignGuide, error) {
	return callJSON[SignGuide](ctx, s.c, http.MethodGet, "/sign/guide", nil)
}

// Verify is the public verification of a signed PDF (read in memory, never stored; anyone may call it): each
// signature, the verdict and the envelope of Sculdoc Sign it belongs to. fileName is `document.pdf` when empty.
func (s *SignService) Verify(ctx context.Context, pdf []byte, fileName string) (*SignVerification, error) {
	if fileName == "" {
		fileName = "document.pdf"
	}
	return postForm[SignVerification](ctx, s.c, "/sign/public/verify", pdf, fileName, nil)
}

// VerifyDigest tells whether an envelope recorded a document of this SHA-256 digest (Record), without sending the
// PDF.
func (s *SignService) VerifyDigest(ctx context.Context, envelopeID, sha256 string) (*SignVerification, error) {
	return callJSON[SignVerification](ctx, s.c, http.MethodPost, "/sign/public/verify", fields{"envelopeId": envelopeID, "sha256": sha256})
}
