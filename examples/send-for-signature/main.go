// Tour of Sculdoc Sign against a Sculdoc API: render a document and send it for signature by its render id, upload a
// PDF whose anchors place the fields, send it, hand a signing URL to a recipient, verify a PDF, then cancel both
// envelopes and handle a typed error. Two keys: one of access `render` renders, one of access `sign` sends.
//
//	SCULDOC_API_KEY   API key of access `render` (or `publish`) of the organization (required)
//	SCULDOC_SIGN_KEY  API key of access `sign` of the same organization (required)
//	SCULDOC_URL       origin of the API (default https://sculdoc.com)
//	SCULDOC_TEMPLATE  slug of a published template (default certificate)
//	SCULDOC_VERSION   version number to pin (default 1)
//	SCULDOC_DATA      JSON file with data following the contract of that version (required)
//	SCULDOC_SIGN_PDF  PDF with the anchors {{sign:client}} and {{sign:provider}} (required:
//	                  examples/sign/service-agreement.pdf of the repository)
//
//	go run ./examples/send-for-signature
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"

	sculdoc "github.com/Supscale/sculdoc-go"
	"github.com/Supscale/sculdoc-go/model"
)

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	if fallback == "" {
		log.Fatalf("%s is required", name)
	}
	return fallback
}

func main() {
	ctx := context.Background()
	baseURL := env("SCULDOC_URL", "https://sculdoc.com")
	// #region sample
	// one key renders, the other sends for signature
	renderer := sculdoc.New(baseURL, env("SCULDOC_API_KEY", ""))
	client := sculdoc.New(baseURL, env("SCULDOC_SIGN_KEY", ""))
	// #endregion

	// 1. Generate, then have it signed: the stored PDF of a render is sent as it is (a page of signatures is added for
	//    the signer no field places); the `simple` preset verifies the signer by the link e-mailed to them
	template := env("SCULDOC_TEMPLATE", "certificate")
	version, err := strconv.Atoi(env("SCULDOC_VERSION", "1"))
	if err != nil {
		log.Fatalf("SCULDOC_VERSION: %v", err)
	}
	raw, err := os.ReadFile(env("SCULDOC_DATA", ""))
	if err != nil {
		log.Fatal(err)
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		log.Fatalf("SCULDOC_DATA: %v", err)
	}
	// #region sample
	rendered, err := renderer.Render(ctx, sculdoc.RenderRequest{Template: template, Version: sculdoc.Pinned(version), Data: data})
	if err != nil {
		log.Fatal(err)
	}
	fromRender, err := client.Sign.FromRender(ctx, rendered.RenderID, sculdoc.SignEnvelopeOptions{
		Title: fmt.Sprintf("%s v%d", template, version),
		Recipients: []sculdoc.SignRecipientInput{
			{Key: model.PtrString("client"), Name: "Ada Example", Email: "ada@example.com", Preset: model.SIGNPRESET_SIMPLE.Ptr()},
		},
		Send: true,
	})
	if err != nil {
		log.Fatal(err)
	}
	// #endregion
	if _, err := rendered.Bytes(); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("envelope %s (render %s): %s\n", fromRender.Id, rendered.RenderID, fromRender.Status)

	// 2. Upload a PDF: its anchors place the fields of each recipient by its key; the client also confirms a code
	//    e-mailed to them, and only the evidence is kept once the envelope is closed (KeepDocuments false)
	pdf, err := os.ReadFile(env("SCULDOC_SIGN_PDF", ""))
	if err != nil {
		log.Fatal(err)
	}
	keepDocuments := false
	draft, err := client.Sign.Create(ctx, pdf, "service-agreement.pdf", sculdoc.SignEnvelopeOptions{
		Title:        "Service agreement",
		DocumentType: "service-agreement",
		Recipients: []sculdoc.SignRecipientInput{
			{
				Key: model.PtrString("client"), Name: "Ada Example", Email: "ada@example.com",
				Verifications: []model.SignVerificationKind{model.SIGNVERIFICATIONKIND_EMAIL_LINK, model.SIGNVERIFICATIONKIND_EMAIL_CODE},
			},
			{Key: model.PtrString("provider"), Name: "Grace Example", Email: "grace@example.com", Preset: model.SIGNPRESET_SIMPLE.Ptr()},
		},
		KeepDocuments: &keepDocuments,
	})
	if err != nil {
		log.Fatal(err)
	}
	for _, r := range draft.Recipients {
		var fields, verifications []string
		for _, f := range draft.Fields {
			if f.RecipientId == r.Id {
				fields = append(fields, fmt.Sprintf("%s (%s)", f.Type, f.Source))
			}
		}
		for _, v := range r.Verifications {
			verifications = append(verifications, string(v))
		}
		fmt.Printf("  %s: level %s, %s, fields %s\n", r.GetKey(), r.Level, strings.Join(verifications, "+"), strings.Join(fields, ", "))
	}

	// 3. Send the draft, then hand a signing URL (one hour) to a recipient your application identified itself
	sent, err := client.Sign.Send(ctx, draft.Id)
	if err != nil {
		log.Fatal(err)
	}
	var provider *model.SignRecipient
	for i := range sent.Recipients {
		if sent.Recipients[i].GetKey() == "provider" {
			provider = &sent.Recipients[i]
		}
	}
	if provider == nil {
		log.Fatal("no provider in the envelope")
	}
	link, err := client.Sign.SigningURL(ctx, sent.Id, provider.Id)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("envelope %s: %s, signing URL of %s until %s\n", sent.Id, sent.Status, provider.Name, link.ExpiresAt.UTC().Format("2006-01-02T15:04:05.000Z07:00"))
	detail, err := client.Sign.Get(ctx, sent.Id)
	if err != nil {
		log.Fatal(err)
	}
	chain := "BROKEN"
	if detail.Chain.Valid {
		chain = "valid"
	}
	fmt.Printf("journal: %d event(s), chain %s\n", len(detail.Events), chain)

	// 4. Public verification of a PDF (anyone may call it): the document to sign carries no signature yet
	prepared, err := client.Sign.Document(ctx, sent.Id, sculdoc.SignDocumentPrepared)
	if err != nil {
		log.Fatal(err)
	}
	verification, err := client.Sign.Verify(ctx, prepared, "service-agreement.pdf")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("verification of the document to sign: %s\n", verification.GetVerdict())

	// 5. Cancel both envelopes; a canceled envelope cannot be sent again: an ErrConflict with its stable code
	for _, id := range []string{fromRender.Id, sent.Id} {
		if _, err := client.Sign.Cancel(ctx, id, "Example"); err != nil {
			log.Fatal(err)
		}
	}
	_, err = client.Sign.Send(ctx, sent.Id)
	var refused *sculdoc.APIError
	if !errors.Is(err, sculdoc.ErrConflict) || !errors.As(err, &refused) {
		log.Fatalf("a canceled envelope should not be sent, got %v", err)
	}
	fmt.Printf("refused as expected: %d %s, request %s\n", refused.Status, refused.Code, refused.RequestID)
}
