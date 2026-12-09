// End-to-end tour of the client against a Sculdoc API: validate data against the contract of a pinned version,
// render it, render a batch of two documents as a ZIP archive, then handle a typed error.
//
//	SCULDOC_API_KEY  API key of the organization (required)
//	SCULDOC_URL      origin of the API (default https://sculdoc.com)
//	SCULDOC_TEMPLATE slug of a published template (default certificate)
//	SCULDOC_VERSION  version number to pin (default 1)
//	SCULDOC_DATA     JSON file with data following the contract of that version (required)
//	SCULDOC_OUT      directory of the rendered PDF (default: the current directory)
//
//	go run ./examples/render-certificate
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"

	sculdoc "github.com/Supscale/sculdoc-go"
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

func randomID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		log.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func main() {
	ctx := context.Background()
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
	client := sculdoc.New(env("SCULDOC_URL", "https://sculdoc.com"), env("SCULDOC_API_KEY", ""))
	// #endregion
	pinned := sculdoc.Pinned(version)

	// 1. Dry run: the data is checked against the contract of the version, every issue with its JSON path
	report, err := client.Validate(ctx, sculdoc.ValidateRequest{Template: template, Version: pinned, Data: data})
	if err != nil {
		log.Fatal(err)
	}
	if !report.Valid {
		for _, issue := range report.Issues {
			log.Printf("%s: %s", issue.Path, issue.Message)
		}
		os.Exit(1)
	}
	fmt.Printf("data valid for %s v%d\n", template, version)

	// 2. Synchronous render of the pinned version (production callers never render `latest`)
	// #region sample
	pdf, err := client.Render(ctx, sculdoc.RenderRequest{Template: template, Version: sculdoc.Pinned(version), Data: data})
	if err != nil {
		log.Fatal(err)
	}
	file := filepath.Join(env("SCULDOC_OUT", "."), fmt.Sprintf("%s-v%d.pdf", template, version))
	if _, err := pdf.Save(file); err != nil {
		log.Fatal(err)
	}
	// #endregion
	fmt.Printf("render %s: %d page(s), sha256 %s -> %s\n", pdf.RenderID, pdf.Pages, pdf.SHA256, file)

	// 3. Batch of two documents in one ZIP archive, polled with exponential backoff; the idempotency key makes a retry
	//    of this call return the same job
	job, err := client.RunJob(ctx, sculdoc.JobRequest{
		Template: template,
		Version:  pinned,
		Items:    []sculdoc.BatchItem{{Data: data, Filename: "first.pdf"}, {Data: data, Filename: "second.pdf"}},
		Output:   sculdoc.OutputZip,
	}, sculdoc.WaitOptions{}, sculdoc.WithIdempotencyKey("example-"+randomID()))
	if err != nil {
		log.Fatal(err)
	}
	archive, err := client.JobOutput(ctx, job.Id)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("job %s: %s, %d bytes, %s\n", job.Id, archive.ContentType, archive.Size, archive.Url)

	// 4. Typed errors: data the contract refuses is a 422 (ErrValidation) with its stable code and issues
	_, err = client.Render(ctx, sculdoc.RenderRequest{Template: template, Version: pinned, Data: map[string]any{}})
	var refused *sculdoc.APIError
	if !errors.Is(err, sculdoc.ErrValidation) || !errors.As(err, &refused) {
		log.Fatalf("empty data should have been refused, got %v", err)
	}
	fmt.Printf("refused as expected: %d %s, %d issue(s), request %s\n", refused.Status, refused.Code, len(refused.Issues), refused.RequestID)
}
