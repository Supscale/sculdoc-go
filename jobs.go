package sculdoc

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

// WaitOptions is the polling of a job or an import, with exponential backoff. The zero value polls after 500 ms,
// doubles the delay up to 15 s, and gives up after 10 minutes; a deadline or a cancellation of the context ends the
// wait too.
type WaitOptions struct {
	// Timeout is the longest wait; 10 minutes when zero.
	Timeout time.Duration
	// InitialDelay is the delay before the second poll, doubled after each poll; 500 ms when zero.
	InitialDelay time.Duration
	// MaxDelay is the longest delay between two polls; 15 s when zero.
	MaxDelay time.Duration
}

func (o WaitOptions) withDefaults() WaitOptions {
	if o.Timeout <= 0 {
		o.Timeout = 10 * time.Minute
	}
	if o.InitialDelay <= 0 {
		o.InitialDelay = 500 * time.Millisecond
	}
	if o.MaxDelay <= 0 {
		o.MaxDelay = 15 * time.Second
	}
	return o
}

// poll calls get until done says the resource ended, waiting with exponential backoff between calls; timeout is
// called with the last state when the wait ends first.
func poll[T any](ctx context.Context, o WaitOptions, get func(context.Context) (*T, error), done func(*T) (bool, error), timeout func(*T) error) (*T, error) {
	o = o.withDefaults()
	deadline := time.Now().Add(o.Timeout)
	delay := o.InitialDelay
	for {
		current, err := get(ctx)
		if err != nil {
			return nil, err
		}
		if ended, err := done(current); ended || err != nil {
			return current, err
		}
		left := time.Until(deadline)
		if left <= 0 {
			return current, timeout(current)
		}
		timer := time.NewTimer(min(delay, left))
		select {
		case <-ctx.Done():
			timer.Stop()
			return current, ctx.Err()
		case <-timer.C:
		}
		delay = min(delay*2, o.MaxDelay)
	}
}

// SubmitJob submits an asynchronous job: one document, or a batch (Items). It returns at once; poll with
// [Client.WaitForJob], or give a CallbackURL to be notified when the job ends.
func (c *Client) SubmitJob(ctx context.Context, r JobRequest, opts ...CallOption) (*JobAccepted, error) {
	job, err := callJSON[JobAccepted](ctx, c, http.MethodPost, "/jobs", r.body(), opts...)
	if err != nil {
		return nil, err
	}
	c.warn(job.Warnings)
	return job, nil
}

// GetJob returns the current state of a job.
func (c *Client) GetJob(ctx context.Context, id string) (*Job, error) {
	return callJSON[Job](ctx, c, http.MethodGet, "/jobs/"+segment(id), nil)
}

// WaitForJob polls a job with exponential backoff until it ends, and returns the succeeded job. A failed job is a
// [*JobFailedError]; a wait that ends first is a [*JobTimeoutError] (the job goes on).
func (c *Client) WaitForJob(ctx context.Context, id string, o WaitOptions) (*Job, error) {
	return poll(ctx, o,
		func(ctx context.Context) (*Job, error) { return c.GetJob(ctx, id) },
		func(j *Job) (bool, error) {
			switch j.Status {
			case "succeeded":
				return true, nil
			case "failed":
				return true, &JobFailedError{Job: j}
			}
			return false, nil
		},
		func(j *Job) error { return &JobTimeoutError{Job: j} },
	)
}

// RunJob submits a job and waits for its end: [Client.SubmitJob], then [Client.WaitForJob].
func (c *Client) RunJob(ctx context.Context, r JobRequest, o WaitOptions, opts ...CallOption) (*Job, error) {
	job, err := c.SubmitJob(ctx, r, opts...)
	if err != nil {
		return nil, err
	}
	return c.WaitForJob(ctx, job.Id, o)
}

// JobItemsQuery filters and paginates the documents of a batch.
type JobItemsQuery struct {
	// Status keeps the items in this status only: queued, running, succeeded or failed.
	Status string
	// Limit is the size of the page (100 by default, 1,000 at most).
	Limit int
	// Cursor is the NextCursor of the previous page.
	Cursor string
}

// JobItems returns one page of the documents of a batch, with their render and their error; pass NextCursor as
// Cursor for the next one (unset on the last page).
func (c *Client) JobItems(ctx context.Context, id string, q JobItemsQuery) (*JobItemsPage, error) {
	limit := ""
	if q.Limit > 0 {
		limit = strconv.Itoa(q.Limit)
	}
	path := "/jobs/" + segment(id) + "/items" + query(map[string]string{"status": q.Status, "limit": limit, "cursor": q.Cursor})
	return callJSON[JobItemsPage](ctx, c, http.MethodGet, path, nil)
}

// JobOutput returns a time-limited signed URL of the ZIP archive or of the merged PDF of a succeeded batch.
func (c *Client) JobOutput(ctx context.Context, id string) (*JobOutput, error) {
	return callJSON[JobOutput](ctx, c, http.MethodGet, "/jobs/"+segment(id)+"/output", nil)
}
