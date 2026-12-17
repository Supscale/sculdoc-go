package sculdoc_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"testing"
	"time"

	sculdoc "github.com/Supscale/sculdoc-go"
	"github.com/Supscale/sculdoc-go/model"
)

// envelope is an envelope as the API answers it, with its fields and placement (SignEnvelopePlaced); extra fields
// are ignored by the narrower models.
func envelope(status string) map[string]any {
	return map[string]any{
		"id": "env_1", "title": "Contract", "message": nil, "status": status, "signingOrder": "parallel", "locale": "en",
		"expiresInDays": 30, "expiresAt": nil, "reminderDays": []int{2, 5}, "policyVersion": "1.0",
		"document": map[string]any{
			"name": "contract.pdf", "pages": 1, "bytes": 3, "source": "upload", "renderId": nil, "originalSha256": "aa",
			"preparedSha256": nil, "finalSha256": nil, "proofSha256": nil, "kept": true, "availableUntil": nil, "deletedAt": nil,
		},
		"documentType": nil, "documentCountry": nil, "levelAcknowledged": false,
		"createdBy": map[string]any{"type": "api_key", "id": "key_1", "label": nil},
		"createdAt": "2026-11-28T10:00:00.000Z", "sentAt": nil, "completedAt": nil, "declinedAt": nil, "expiredAt": nil,
		"canceledAt": nil, "cancelReason": nil, "recipients": []any{}, "fields": []any{},
		"placement": map[string]any{
			"pageSizes": []any{}, "pdfFields": []any{}, "anchors": []any{}, "warnings": []any{}, "hideAnchors": true,
			"signaturePage": "auto", "invisibleSignatures": false,
		},
	}
}

func verification() map[string]any {
	return map[string]any{
		"document": map[string]any{"sha256": "ab", "bytes": 4, "pages": 1}, "verdict": "unsigned", "trusted": false,
		"level": nil, "changesAfterLastSignature": nil, "signatures": []any{}, "record": nil, "mandate": nil,
	}
}

// formOf reads the multipart body of a request: its text parts and its file parts.
func formOf(t *testing.T, r seen) *multipart.Form {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(r.header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		t.Fatalf("content type %q", r.header.Get("Content-Type"))
	}
	form, err := multipart.NewReader(bytes.NewReader(r.raw), params["boundary"]).ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	return form
}

// fileOf returns the name, content type and content of the file part `document`.
func fileOf(t *testing.T, form *multipart.Form) (string, string, []byte) {
	t.Helper()
	files := form.File["document"]
	if len(files) != 1 {
		t.Fatalf("file parts %v", form.File)
	}
	f, err := files[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	content, _ := io.ReadAll(f)
	return files[0].Filename, files[0].Header.Get("Content-Type"), content
}

func TestSignCreatesAnEnvelopeFromAPDFOrARender(t *testing.T) {
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/sign/envelopes": jsonAnswer(http.StatusCreated, envelope("draft")),
	})
	client := api.client()
	ctx := context.Background()
	keep := false
	recipients := []sculdoc.SignRecipientInput{{Key: model.PtrString("client"), Name: "Ada", Email: "ada@example.com", Preset: model.SIGNPRESET_SIMPLE.Ptr()}}
	draft, err := client.Sign.Create(ctx, []byte{1, 2, 3}, "contrat.pdf", sculdoc.SignEnvelopeOptions{
		Title:         "Contrat",
		Recipients:    recipients,
		KeepDocuments: &keep,
	})
	if err != nil {
		t.Fatal(err)
	}
	if draft.Id != "env_1" || draft.Status != model.SIGNENVELOPESTATUS_DRAFT || !draft.Placement.HideAnchors {
		t.Fatalf("unexpected envelope %+v", draft)
	}
	r := api.last()
	if r.header.Get("x-api-key") != "sk_test" || r.header.Get("Accept") != "application/json" {
		t.Fatalf("unexpected headers %v", r.header)
	}
	form := formOf(t, r)
	want := `{"keepDocuments":false,"recipients":[{"email":"ada@example.com","key":"client","name":"Ada","preset":"simple"}],"title":"Contrat"}`
	if got := form.Value["envelope"]; len(got) != 1 || got[0] != want {
		t.Fatalf("envelope part %q, want %s", got, want)
	}
	if name, contentType, content := fileOf(t, form); name != "contrat.pdf" || contentType != "application/pdf" || !bytes.Equal(content, []byte{1, 2, 3}) {
		t.Fatalf("document part %q %q %v", name, contentType, content)
	}

	sent, err := client.Sign.FromRender(ctx, "rnd_1", sculdoc.SignEnvelopeOptions{
		Title:             "Bail",
		Recipients:        recipients,
		DocumentType:      "residential-lease",
		LevelAcknowledged: true,
		ReminderDays:      []int{},
		Send:              true,
	})
	if err != nil || sent.Id != "env_1" {
		t.Fatalf("from render %+v, %v", sent, err)
	}
	r = api.last()
	if r.header.Get("Content-Type") != "application/json" {
		t.Fatalf("content type %q", r.header.Get("Content-Type"))
	}
	want = `{"documentType":"residential-lease","levelAcknowledged":true,"recipients":[{"email":"ada@example.com","key":"client","name":"Ada","preset":"simple"}],"reminderDays":[],"renderId":"rnd_1","send":true,"title":"Bail"}`
	if got, _ := json.Marshal(r.body); string(got) != want {
		t.Fatalf("body %s, want %s", got, want)
	}
}

func TestSignRoutes(t *testing.T) {
	sent := envelope("sent")
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/sign/envelopes/env 1/cancel":                       jsonAnswer(http.StatusOK, envelope("canceled")),
		"POST /v1/sign/envelopes/env_1/remind":                       jsonAnswer(http.StatusOK, map[string]any{"reminded": 1}),
		"POST /v1/sign/envelopes/env_1/recipients/rcp_1/reassign":    jsonAnswer(http.StatusOK, sent),
		"POST /v1/sign/envelopes/env_1/recipients/rcp_1/otp/unblock": jsonAnswer(http.StatusOK, sent),
		"POST /v1/sign/envelopes/env_1/recipients/rcp_1/signing-url": jsonAnswer(http.StatusCreated, map[string]any{"url": "https://sculdoc.test/s/abc", "expiresAt": "2026-11-28T11:00:00.000Z"}),
		"POST /v1/sign/envelopes/env_1/duplicate":                    jsonAnswer(http.StatusCreated, envelope("draft")),
		"GET /v1/sign/envelopes":                                     jsonAnswer(http.StatusOK, map[string]any{"items": []any{sent}, "nextCursor": nil}),
		"PUT /v1/sign/envelopes/env_1/fields":                        jsonAnswer(http.StatusOK, envelope("draft")),
		"PATCH /v1/sign/envelopes/env_1":                             jsonAnswer(http.StatusOK, envelope("draft")),
		"DELETE /v1/sign/envelopes/env_1":                            func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) },
		"GET /v1/sign/envelopes/env_1/recipients/rcp_1/appearance":   func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("\x89PNG")) },
		"GET /v1/sign/envelopes/env_1/pages/0":                       func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("\x89PNG")) },
		"GET /v1/sign/envelopes/env_1/proof":                         func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("%PDF proof")) },
		"GET /v1/sign/envelopes/env_1/document":                      func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("%PDF")) },
	})
	client := api.client()
	ctx := context.Background()

	canceled, err := client.Sign.Cancel(ctx, "env 1", "Erreur")
	if err != nil || canceled.Status != model.SIGNENVELOPESTATUS_CANCELED {
		t.Fatalf("cancel %+v, %v", canceled, err)
	}
	if got, _ := json.Marshal(api.last().body); string(got) != `{"reason":"Erreur"}` {
		t.Fatalf("cancel body %s", got)
	}
	if _, err := client.Sign.Cancel(ctx, "env 1", ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := json.Marshal(api.last().body); string(got) != `{"reason":null}` {
		t.Fatalf("cancel body without reason %s", got)
	}

	if n, err := client.Sign.Remind(ctx, "env_1", "rcp_1"); err != nil || n != 1 {
		t.Fatalf("remind %d, %v", n, err)
	}
	if got, _ := json.Marshal(api.last().body); string(got) != `{"recipientIds":["rcp_1"]}` {
		t.Fatalf("remind body %s", got)
	}
	if _, err := client.Sign.Remind(ctx, "env_1"); err != nil || len(api.last().raw) != 0 {
		t.Fatalf("remind of everyone: %v, body %q", err, api.last().raw)
	}

	if _, err := client.Sign.Reassign(ctx, "env_1", "rcp_1", "ada@example.org", ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := json.Marshal(api.last().body); string(got) != `{"email":"ada@example.org"}` {
		t.Fatalf("reassign body %s", got)
	}
	if _, err := client.Sign.UnblockOTP(ctx, "env_1", "rcp_1"); err != nil || api.last().path != "/v1/sign/envelopes/env_1/recipients/rcp_1/otp/unblock" {
		t.Fatalf("unblock: %v", err)
	}
	link, err := client.Sign.SigningURL(ctx, "env_1", "rcp_1")
	if err != nil || link.Url != "https://sculdoc.test/s/abc" || !link.ExpiresAt.Equal(time.Date(2026, 11, 28, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("signing URL %+v, %v", link, err)
	}
	if dup, err := client.Sign.Duplicate(ctx, "env_1"); err != nil || dup.Status != model.SIGNENVELOPESTATUS_DRAFT {
		t.Fatalf("duplicate %+v, %v", dup, err)
	}

	page, err := client.Sign.List(ctx, sculdoc.SignListQuery{Q: "ada", From: "2026-11-01", Limit: 10})
	if err != nil || len(page.Items) != 1 || page.NextCursor.Get() != nil {
		t.Fatalf("list %+v, %v", page, err)
	}
	if q := api.last().query; q != "from=2026-11-01&limit=10&q=ada" {
		t.Fatalf("list query %q", q)
	}

	update := sculdoc.SignFieldsUpdate{Fields: []model.SignFieldsUpdateFieldsInner{
		{SignFieldsUpdateFieldsInnerAnyOf1: &model.SignFieldsUpdateFieldsInnerAnyOf1{Recipient: "client", Page: 0, Box: []float32{50, 50, 250, 110}}},
	}}
	if _, err := client.Sign.SetFields(ctx, "env_1", update); err != nil {
		t.Fatal(err)
	}
	if got, _ := json.Marshal(api.last().body); string(got) != `{"fields":[{"box":[50,50,250,110],"page":0,"recipient":"client"}]}` {
		t.Fatalf("fields body %s", got)
	}
	changes := sculdoc.SignEnvelopeUpdate{Title: model.PtrString("Devis v2"), Recipients: []model.SignRecipientUpdate{{Id: model.PtrString("rcp_1"), Name: "Ada", Email: "ada@example.com"}}}
	if _, err := client.Sign.Update(ctx, "env_1", changes); err != nil || api.last().method != http.MethodPatch {
		t.Fatalf("update: %v", err)
	}
	if got, _ := json.Marshal(api.last().body); string(got) != `{"recipients":[{"email":"ada@example.com","id":"rcp_1","name":"Ada"}],"title":"Devis v2"}` {
		t.Fatalf("update body %s", got)
	}
	if err := client.Sign.Delete(ctx, "env_1"); err != nil || api.last().method != http.MethodDelete {
		t.Fatalf("delete: %v", err)
	}

	pdf, err := client.Sign.Document(ctx, "env_1", "")
	if err != nil || string(pdf) != "%PDF" {
		t.Fatalf("document %q, %v", pdf, err)
	}
	if r := api.last(); r.query != "version=final" || r.header.Get("Accept") != "application/pdf" {
		t.Fatalf("document query %q, accept %q", r.query, r.header.Get("Accept"))
	}
	if _, err := client.Sign.Document(ctx, "env_1", sculdoc.SignDocumentPrepared); err != nil || api.last().query != "version=prepared" {
		t.Fatalf("prepared document: %v, query %q", err, api.last().query)
	}
	if proof, err := client.Sign.Proof(ctx, "env_1"); err != nil || string(proof) != "%PDF proof" || api.last().header.Get("Accept") != "application/pdf" {
		t.Fatalf("proof %q, %v", proof, err)
	}
	if png, err := client.Sign.Page(ctx, "env_1", 0, 0); err != nil || string(png) != "\x89PNG" || api.last().query != "width=1000" || api.last().header.Get("Accept") != "image/png" {
		t.Fatalf("page %q, %v, query %q", png, err, api.last().query)
	}
	if png, err := client.Sign.Appearance(ctx, "env_1", "rcp_1"); err != nil || string(png) != "\x89PNG" || api.last().header.Get("Accept") != "image/png" {
		t.Fatalf("appearance %q, %v", png, err)
	}
}

func TestSignVerifiesAPDFOrADigest(t *testing.T) {
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/sign/public/verify": jsonAnswer(http.StatusOK, verification()),
	})
	client := api.client()
	ctx := context.Background()
	v, err := client.Sign.Verify(ctx, []byte("%PDF"), "final.pdf")
	if err != nil || v.Verdict.Get() == nil || *v.Verdict.Get() != "unsigned" {
		t.Fatalf("verification %+v, %v", v, err)
	}
	form := formOf(t, api.last())
	if name, contentType, content := fileOf(t, form); name != "final.pdf" || contentType != "application/pdf" || string(content) != "%PDF" {
		t.Fatalf("document part %q %q %q", name, contentType, content)
	}
	if len(form.Value) != 0 {
		t.Fatalf("unexpected text parts %v", form.Value)
	}
	if _, err := client.Sign.VerifyDigest(ctx, "env_1", "ab"); err != nil {
		t.Fatal(err)
	}
	r := api.last()
	if got, _ := json.Marshal(r.body); r.header.Get("Content-Type") != "application/json" || string(got) != `{"envelopeId":"env_1","sha256":"ab"}` {
		t.Fatalf("digest request %q %s", r.header.Get("Content-Type"), got)
	}
}

func TestSignErrorsAreTyped(t *testing.T) {
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"POST /v1/sign/envelopes/env_1/send": jsonAnswer(http.StatusConflict, map[string]any{
			"error":     map[string]any{"code": "sign.not_draft", "message": "the envelope is not a draft"},
			"requestId": "req_9",
		}),
	})
	_, err := api.client().Sign.Send(context.Background(), "env_1")
	var apiErr *sculdoc.APIError
	if !errors.Is(err, sculdoc.ErrConflict) || !errors.As(err, &apiErr) || apiErr.Code != "sign.not_draft" || apiErr.RequestID != "req_9" {
		t.Fatalf("expected a conflict sign.not_draft, got %v", err)
	}
}
