package sculdoc_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	sculdoc "github.com/Supscale/sculdoc-go"
)

const secret = "whsec_test"

var body = []byte(`{"id":"evt_1","type":"job.completed","createdAt":"2026-11-28T10:00:00.000Z","organizationId":"org_1","data":{"jobId":"job_1"}}`)

func sign(key string, t int64, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(key))
	fmt.Fprintf(mac, "%d.", t)
	mac.Write(payload)
	return fmt.Sprintf("t=%d,v1=%s", t, hex.EncodeToString(mac.Sum(nil)))
}

func TestVerifyWebhookReturnsTheEvent(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	event, err := sculdoc.VerifyWebhook(secret, sign(secret, now.Unix(), body), body, sculdoc.VerifyOptions{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		JobID string `json:"jobId"`
	}
	if event.ID != "evt_1" || event.Type != sculdoc.EventJobCompleted || event.OrganizationID != "org_1" ||
		json.Unmarshal(event.Data, &data) != nil || data.JobID != "job_1" {
		t.Fatalf("unexpected event %+v", event)
	}
}

func TestVerifyWebhookRefusesForgeriesAndReplays(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	tampered := append([]byte{}, body...)
	tampered[10] = 'X'
	cases := map[string]struct {
		header  string
		payload []byte
	}{
		"tampered body":   {sign(secret, now.Unix(), body), tampered},
		"another secret":  {sign("whsec_other", now.Unix(), body), body},
		"old timestamp":   {sign(secret, now.Add(-6*time.Minute).Unix(), body), body},
		"future":          {sign(secret, now.Add(6*time.Minute).Unix(), body), body},
		"malformed":       {"v1=abc", body},
		"empty":           {"", body},
		"not an envelope": {sign(secret, now.Unix(), []byte(`[1]`)), []byte(`[1]`)},
	}
	for name, c := range cases {
		if _, err := sculdoc.VerifyWebhook(secret, c.header, c.payload, sculdoc.VerifyOptions{Now: now}); !errors.Is(err, sculdoc.ErrWebhookSignature) {
			t.Errorf("%s: expected ErrWebhookSignature, got %v", name, err)
		}
	}
}

func TestVerifyWebhookRecognizesTheEventsOfSign(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	completed := []byte(`{"id":"evt_2","type":"envelope.completed","createdAt":"2026-11-28T10:00:00.000Z","organizationId":"org_1",` +
		`"data":{"envelopeId":"env_1","title":"Contract","status":"completed","finalSha256":"f","proofSha256":"p"}}`)
	event, err := sculdoc.VerifyWebhook(secret, sign(secret, now.Unix(), completed), completed, sculdoc.VerifyOptions{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if !sculdoc.IsSignEvent(event) || event.Type != sculdoc.EventEnvelopeCompleted {
		t.Fatalf("expected an event of Sign, got %+v", event)
	}
	var data sculdoc.SignWebhookData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data.EnvelopeID != "env_1" || data.Status != "completed" || data.FinalSHA256 != "f" || data.ProofSHA256 != "p" || data.Reason != nil {
		t.Fatalf("unexpected data %+v", data)
	}
	jobEvent, err := sculdoc.VerifyWebhook(secret, sign(secret, now.Unix(), body), body, sculdoc.VerifyOptions{Now: now})
	if err != nil || sculdoc.IsSignEvent(jobEvent) {
		t.Fatalf("a job event is not one of Sign: %v", err)
	}
}
