package sculdoc

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// SignatureHeader is the header carrying the signature of a webhook delivery or a job callback.
const SignatureHeader = "X-Sculdoc-Signature"

// Types of the events delivered by webhooks and job callbacks.
const (
	EventJobCompleted            = "job.completed"
	EventJobFailed               = "job.failed"
	EventJobLost                 = "job.lost"
	EventVersionPublished        = "version.published"
	EventVersionDeprecated       = "version.deprecated"
	EventImportCompleted         = "import.completed"
	EventImportFailed            = "import.failed"
	EventLibraryVersionPublished = "library.version.published"
	EventConformanceFailed       = "conformance.failed"

	// Sculdoc Sign: the payload is a [SignWebhookData] ([IsSignEvent]).
	EventEnvelopeSent      = "envelope.sent"
	EventEnvelopeViewed    = "envelope.viewed"
	EventRecipientSigned   = "recipient.signed"
	EventRecipientDeclined = "recipient.declined"
	EventEnvelopeCompleted = "envelope.completed"
	EventEnvelopeExpired   = "envelope.expired"
	EventEnvelopeCanceled  = "envelope.canceled"

	// Mandates of the advanced electronic seal of the organization.
	EventSealMandateActivated = "seal_mandate.activated"
	EventSealMandateCanceled  = "seal_mandate.canceled"
	EventSealMandateRevoked   = "seal_mandate.revoked"
	EventSealMandateExpired   = "seal_mandate.expired"
)

// SignWebhookData is the payload of the events of Sculdoc Sign (`envelope.*`, `recipient.*`): the envelope, and the
// recipient (`recipient.*`, `envelope.viewed`), the reason (`recipient.declined`, `envelope.canceled`) or the digests
// (`envelope.completed`). Decode [WebhookEvent.Data] into it when [IsSignEvent] is true.
type SignWebhookData struct {
	// EnvelopeID is the id of the envelope.
	EnvelopeID string `json:"envelopeId"`
	// Title of the envelope.
	Title string `json:"title"`
	// Status is the state of the envelope after the event: `sent`, `completed`, `declined`, `expired`, `canceled`.
	Status string `json:"status"`
	// RecipientID is the recipient of the event (`recipient.*`, `envelope.viewed`).
	RecipientID string `json:"recipientId,omitempty"`
	// Email is the address of that recipient.
	Email string `json:"email,omitempty"`
	// Reason of a refusal or a cancellation; nil when none was given.
	Reason *string `json:"reason,omitempty"`
	// FinalSHA256 is the SHA-256 of the final document (`envelope.completed`).
	FinalSHA256 string `json:"finalSha256,omitempty"`
	// ProofSHA256 is the SHA-256 of the evidence file (`envelope.completed`).
	ProofSHA256 string `json:"proofSha256,omitempty"`
}

// IsSignEvent reports whether an event is one of Sculdoc Sign (`envelope.*`, `recipient.*`), whose Data is a
// [SignWebhookData].
func IsSignEvent(event *WebhookEvent) bool {
	return event != nil && (strings.HasPrefix(event.Type, "envelope.") || strings.HasPrefix(event.Type, "recipient."))
}

// WebhookEvent is a verified event.
type WebhookEvent struct {
	// ID of the event: dedupe on it, a delivery may be retried.
	ID string `json:"id"`
	// Type of the event, e.g. [EventJobCompleted] or [EventEnvelopeCompleted].
	Type string `json:"type"`
	// CreatedAt is the time of the event (ISO 8601).
	CreatedAt string `json:"createdAt"`
	// OrganizationID is the organization the event belongs to.
	OrganizationID string `json:"organizationId"`
	// Data is the payload of the event, which depends on its type: decode it into the struct of your choice.
	Data json.RawMessage `json:"data"`
}

// VerifyOptions are the options of [VerifyWebhook].
type VerifyOptions struct {
	// Tolerance is the largest accepted gap between the timestamp of the signature and now; 5 minutes when zero.
	Tolerance time.Duration
	// Now is the current time (tests); time.Now when zero.
	Now time.Time
}

// VerifyWebhook verifies a delivery and returns its event. Each delivery is a POST of a JSON envelope signed with
// HMAC-SHA256 over `<timestamp>.<raw body>`, in the header `X-Sculdoc-Signature: t=<unix seconds>,v1=<hex>`.
//
// secret is the `whsec_…` secret of the subscription, or the callback secret of the organization for the
// callbackUrl of a job; signature is the value of the [SignatureHeader] header; body is the raw body, before any JSON
// parsing. A malformed header, a timestamp out of tolerance (a replay), a wrong signature or a body that is not an
// event envelope is an error matching [ErrWebhookSignature].
func VerifyWebhook(secret, signature string, body []byte, o VerifyOptions) (*WebhookEvent, error) {
	var t, v1 string
	for _, part := range strings.Split(signature, ",") {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "t":
			t = strings.TrimSpace(value)
		case "v1":
			v1 = strings.ToLower(strings.TrimSpace(value))
		}
	}
	seconds, err := strconv.ParseInt(t, 10, 64)
	if err != nil || v1 == "" {
		return nil, fmt.Errorf("%w: malformed signature header", ErrWebhookSignature)
	}
	tolerance := o.Tolerance
	if tolerance <= 0 {
		tolerance = 5 * time.Minute
	}
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	if gap := now.Sub(time.Unix(seconds, 0)); gap > tolerance || gap < -tolerance {
		return nil, fmt.Errorf("%w: timestamp out of tolerance", ErrWebhookSignature)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(t + "."))
	mac.Write(body)
	expected := mac.Sum(nil)
	given, err := hex.DecodeString(v1)
	// hmac.Equal compares in constant time
	if err != nil || !hmac.Equal(expected, given) {
		return nil, fmt.Errorf("%w: signature mismatch", ErrWebhookSignature)
	}
	var event WebhookEvent
	if err := json.Unmarshal(body, &event); err != nil || event.ID == "" {
		return nil, fmt.Errorf("%w: the body is not an event envelope", ErrWebhookSignature)
	}
	return &event, nil
}
