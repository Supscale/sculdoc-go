package sculdoc

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// Sentinel errors of the statuses a caller handles differently: errors.Is(err, ErrValidation) is true for any
// [*APIError] of status 422. Use errors.As with an *APIError to read its code, issues and request id.
var (
	// ErrBadRequest is a 400: malformed request (JSON body, parameters).
	ErrBadRequest = errors.New("sculdoc: bad request")
	// ErrAuthentication is a 401: missing or revoked API key.
	ErrAuthentication = errors.New("sculdoc: authentication failed")
	// ErrPermissionDenied is a 403: the key may not do this (access, folder scope, allowed IPs) or the plan does not
	// include the feature.
	ErrPermissionDenied = errors.New("sculdoc: permission denied")
	// ErrNotFound is a 404: template, version, render, job… not found in the organization of the key.
	ErrNotFound = errors.New("sculdoc: not found")
	// ErrConflict is a 409: conflict with the current state (idempotency key reused with another request…).
	ErrConflict = errors.New("sculdoc: conflict")
	// ErrGone is a 410: archived version, document deleted by the retention policy (`document.expired`), or not kept
	// as its caller asked (`document.not_retained`, with [APIError.Render]).
	ErrGone = errors.New("sculdoc: gone")
	// ErrValidation is a 422: data refused by the contract of the version (issues), publication refused, unpinned
	// version refused.
	ErrValidation = errors.New("sculdoc: validation failed")
	// ErrRateLimit is a 429: rate limit of the key or quota of the organization; see [APIError.RetryAfter].
	ErrRateLimit = errors.New("sculdoc: rate limited")
	// ErrWebhookSignature is returned by [VerifyWebhook] for a delivery whose signature or timestamp does not check out.
	ErrWebhookSignature = errors.New("sculdoc: invalid webhook signature")
)

var sentinels = map[int]error{
	http.StatusBadRequest:          ErrBadRequest,
	http.StatusUnauthorized:        ErrAuthentication,
	http.StatusForbidden:           ErrPermissionDenied,
	http.StatusNotFound:            ErrNotFound,
	http.StatusConflict:            ErrConflict,
	http.StatusGone:                ErrGone,
	http.StatusUnprocessableEntity: ErrValidation,
	http.StatusTooManyRequests:     ErrRateLimit,
}

// Issue is a validation issue: the JSON path of the value at fault and an English message.
type Issue struct {
	// Path is the JSON path of the value at fault, e.g. `$.customer.name`.
	Path string `json:"path"`
	// Message is an English description of the issue, for logs.
	Message string `json:"message"`
	// Code is the stable code of the issue, when the API gives one.
	Code string `json:"code,omitempty"`
}

// APIError is any non-2xx answer of the API.
type APIError struct {
	// Status is the HTTP status.
	Status int
	// Code is the stable machine code, e.g. `data.invalid` (catalogue in the API reference); `http.<status>` when the
	// answer has no error body.
	Code string
	// Message is an English message, meant for logs.
	Message string
	// Issues are the validation issues, each with its JSON path.
	Issues []Issue
	// RequestID is the id of the request, to quote to support.
	RequestID string
	// RetryAfter is, for a 429, the number of seconds before the same request may succeed; 0 when waiting does not
	// help (e.g. storage full) or the API does not tell.
	RetryAfter int
	// Render is, for a 410 `document.not_retained`, the render with its manifest and the SHA-256 of the PDF; nil
	// otherwise.
	Render *Render
}

func (e *APIError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "sculdoc: %s (%d): %s", e.Code, e.Status, e.Message)
	for _, i := range e.Issues {
		fmt.Fprintf(&b, "\n  %s: %s", i.Path, i.Message)
	}
	return b.String()
}

// Is matches the sentinel error of the status: errors.Is(err, ErrNotFound).
func (e *APIError) Is(target error) bool {
	sentinel, ok := sentinels[e.Status]
	return ok && sentinel == target
}

// errorBody is the body of an error answer: { "error": { "code", "message", "issues", "retryAfter" }, "requestId" },
// and the "render" beside the error of `document.not_retained`.
type errorBody struct {
	Error *struct {
		Code       string  `json:"code"`
		Message    string  `json:"message"`
		Issues     []Issue `json:"issues"`
		RetryAfter *int    `json:"retryAfter"`
	} `json:"error"`
	RequestID string          `json:"requestId"`
	Render    json.RawMessage `json:"render"`
}

// newAPIError builds the typed error of a non-2xx answer from its status, body and headers.
func newAPIError(status int, body []byte, header http.Header) *APIError {
	e := &APIError{Status: status, Code: fmt.Sprintf("http.%d", status), Message: fmt.Sprintf("HTTP %d", status)}
	var parsed errorBody
	if json.Unmarshal(body, &parsed) == nil && parsed.Error != nil && parsed.Error.Code != "" {
		e.Code = parsed.Error.Code
		e.Message = parsed.Error.Message
		e.Issues = parsed.Error.Issues
		e.RequestID = parsed.RequestID
		if parsed.Error.RetryAfter != nil {
			e.RetryAfter = *parsed.Error.RetryAfter
		}
		if status == http.StatusGone && len(parsed.Render) > 0 && string(parsed.Render) != "null" {
			var render Render
			if json.Unmarshal(parsed.Render, &render) == nil {
				e.Render = &render
			}
		}
	}
	if status == http.StatusTooManyRequests && e.RetryAfter == 0 {
		if seconds, err := strconv.Atoi(header.Get("Retry-After")); err == nil && seconds > 0 {
			e.RetryAfter = seconds
		}
	}
	return e
}

// JobFailedError is returned by [Client.WaitForJob] for a job that ended in `failed`; Job.Error tells why.
type JobFailedError struct {
	Job *Job
}

func (e *JobFailedError) Error() string {
	if failure := e.Job.Error.Get(); failure != nil {
		return fmt.Sprintf("sculdoc: job %s failed: %s: %s", e.Job.Id, failure.Code, failure.Message)
	}
	return fmt.Sprintf("sculdoc: job %s failed", e.Job.Id)
}

// JobTimeoutError is returned by [Client.WaitForJob] when the wait ended before the job; the job goes on (wait again,
// or use a webhook).
type JobTimeoutError struct {
	Job *Job
}

func (e *JobTimeoutError) Error() string {
	return fmt.Sprintf("sculdoc: job %s still %s after the wait timeout", e.Job.Id, e.Job.Status)
}

// ImportFailedError is returned by [ImportsService.Wait] for an import that ended in `failed`; Import.Error tells why.
type ImportFailedError struct {
	Import *Import
}

func (e *ImportFailedError) Error() string {
	if failure := e.Import.Error.Get(); failure != nil {
		return fmt.Sprintf("sculdoc: import %s failed: %s: %s", e.Import.Id, failure.Code, failure.Message)
	}
	return fmt.Sprintf("sculdoc: import %s failed", e.Import.Id)
}

// ImportTimeoutError is returned by [ImportsService.Wait] when the wait ended before the import; the import goes on.
type ImportTimeoutError struct {
	Import *Import
}

func (e *ImportTimeoutError) Error() string {
	return fmt.Sprintf("sculdoc: import %s still %s after the wait timeout", e.Import.Id, e.Import.Status)
}
