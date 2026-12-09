package sculdoc

import (
	"context"
	"net/http"

	"github.com/Supscale/sculdoc-go/model"
)

// Validate checks data against the contract of a version, without rendering; every issue has a JSON path.
func (c *Client) Validate(ctx context.Context, r ValidateRequest) (*Validation, error) {
	v, err := callJSON[Validation](ctx, c, http.MethodPost, "/validate", r.body())
	if err != nil {
		return nil, err
	}
	c.warn(v.Warnings)
	return v, nil
}

// Templates returns the templates of the organization, or of one folder (folderID not empty).
func (c *Client) Templates(ctx context.Context, folderID string) ([]Template, error) {
	page, err := callJSON[model.ListTemplates200Response](ctx, c, http.MethodGet, "/templates"+query(map[string]string{"folderId": folderID}), nil)
	if err != nil {
		return nil, err
	}
	return page.Templates, nil
}

// Versions returns the published versions of a template, with their status and changelog.
func (c *Client) Versions(ctx context.Context, template string) ([]VersionSummary, error) {
	page, err := callJSON[model.ListVersions200Response](ctx, c, http.MethodGet, "/templates/"+segment(template)+"/versions", nil)
	if err != nil {
		return nil, err
	}
	return page.Versions, nil
}

// GetVersion returns one version of a template ([Pinned], [Latest] or [Draft]).
func (c *Client) GetVersion(ctx context.Context, template string, version VersionRef) (*TemplateVersion, error) {
	if version.IsZero() {
		return nil, errNoVersion
	}
	return callJSON[TemplateVersion](ctx, c, http.MethodGet, "/templates/"+segment(template)+"/versions/"+segment(version.String()), nil)
}

// Schema returns the data contract of a version: a JSON Schema 2020-12 document.
func (c *Client) Schema(ctx context.Context, template string, version VersionRef) (map[string]any, error) {
	if version.IsZero() {
		return nil, errNoVersion
	}
	schema, err := callJSON[map[string]any](ctx, c, http.MethodGet, "/templates/"+segment(template)+"/versions/"+segment(version.String())+"/schema", nil)
	if err != nil {
		return nil, err
	}
	return *schema, nil
}
