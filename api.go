// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jkaninda/okapi/client"
)

const workspaceHeader = "X-Posta-Workspace-Id"

type API struct {
	c   *client.Client
	ctx context.Context
}

type envelope[T any] struct {
	Success bool `json:"success"`
	Data    T    `json:"data"`
}

type page[T any] struct {
	Data     []T `json:"data"`
	Pageable struct {
		TotalPages int `json:"total_pages"`
	} `json:"pageable"`
}

type Template struct {
	ID              uint   `json:"id"`
	Name            string `json:"name"`
	DisplayName     string `json:"display_name"`
	Description     string `json:"description"`
	DefaultLanguage string `json:"default_language"`
	SampleData      string `json:"sample_data"`
	ActiveVersionID *uint  `json:"active_version_id,omitempty"`
}

type StyleSheet struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	CSS         string `json:"css"`
}

type Version struct {
	ID      uint `json:"id"`
	Version int  `json:"version"`
}

type ExportStyleSheet struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name,omitempty"`
	CSS         string `json:"css,omitempty"`
}

type ExportLocalization struct {
	Language        string `json:"language"`
	SubjectTemplate string `json:"subject_template"`
	HTMLTemplate    string `json:"html_template"`
	TextTemplate    string `json:"text_template"`
	BuilderJSON     string `json:"builder_json,omitempty"`
}

type ExportVersion struct {
	Version       int                  `json:"version"`
	SampleData    string               `json:"sample_data"`
	IsActive      bool                 `json:"is_active"`
	StyleSheet    *ExportStyleSheet    `json:"stylesheet,omitempty"`
	Localizations []ExportLocalization `json:"localizations"`
}

type TemplateExport struct {
	Name            string          `json:"name"`
	DisplayName     string          `json:"display_name,omitempty"`
	Description     string          `json:"description"`
	DefaultLanguage string          `json:"default_language"`
	SampleData      string          `json:"sample_data"`
	Versions        []ExportVersion `json:"versions"`
}

// Active returns the active version, falling back to the newest one.
func (e *TemplateExport) Active() *ExportVersion {
	var latest *ExportVersion
	for i := range e.Versions {
		v := &e.Versions[i]
		if v.IsActive {
			return v
		}
		if latest == nil || v.Version > latest.Version {
			latest = v
		}
	}
	return latest
}

// EffectiveSampleData is the template's sample data, or the active version's when the template has none.
func (e *TemplateExport) EffectiveSampleData() string {
	if !sameJSON(e.SampleData, "{}") {
		return e.SampleData
	}
	if v := e.Active(); v != nil {
		return v.SampleData
	}
	return e.SampleData
}

func NewAPI(p Profile, userAgent string) *API {
	opts := []client.Option{
		client.WithBearerToken(p.APIKey),
		client.WithUserAgent(userAgent),
		client.WithTimeout(30 * time.Second),
		// Only idempotent requests are retried by default, so a POST is never sent twice.
		client.WithRetry(client.RetryPolicy{MaxAttempts: 3, BaseDelay: 500 * time.Millisecond, MaxDelay: 4 * time.Second}),
	}
	if p.Workspace != "" {
		opts = append(opts, client.WithHeader(workspaceHeader, p.Workspace))
	}
	return &API{
		c:   client.New(p.URL+"/api/v1/workspaces/current", opts...),
		ctx: context.Background(),
	}
}

func (a *API) ListTemplates() ([]Template, error) {
	return listAll[Template](a, "/templates")
}

func (a *API) ListStyleSheets() ([]StyleSheet, error) {
	return listAll[StyleSheet](a, "/stylesheets")
}

func listAll[T any](a *API, path string) ([]T, error) {
	var all []T
	for p := 0; ; p++ {
		var out page[T]
		err := a.c.Get(path).WithContext(a.ctx).
			QueryParam("page", strconv.Itoa(p)).
			QueryParam("size", "100").
			Decode(&out)
		if err != nil {
			return nil, apiError(err)
		}
		all = append(all, out.Data...)
		if p+1 >= out.Pageable.TotalPages {
			return all, nil
		}
	}
}

func (a *API) ExportTemplate(id uint) (*TemplateExport, error) {
	var out envelope[TemplateExport]
	if err := a.c.Get(fmt.Sprintf("/templates/%d/export", id)).WithContext(a.ctx).Decode(&out); err != nil {
		return nil, apiError(err)
	}
	return &out.Data, nil
}

func (a *API) ImportTemplate(e *TemplateExport) (*Template, error) {
	var out envelope[Template]
	if err := a.c.Post("/templates/import").WithContext(a.ctx).JSONBody(e).Decode(&out); err != nil {
		return nil, apiError(err)
	}
	return &out.Data, nil
}

type templateUpdate struct {
	DisplayName     string  `json:"display_name,omitempty"`
	Description     *string `json:"description,omitempty"`
	DefaultLanguage string  `json:"default_language,omitempty"`
	SampleData      *string `json:"sample_data,omitempty"`
}

func (a *API) UpdateTemplate(id uint, u templateUpdate) error {
	return a.send(a.c.Put(fmt.Sprintf("/templates/%d", id)).JSONBody(u))
}

func (a *API) CreateVersion(templateID uint, styleSheetID *uint, sampleData string) (*Version, error) {
	body := map[string]any{"stylesheet_id": styleSheetID, "sample_data": sampleData}
	var out envelope[Version]
	if err := a.c.Post(fmt.Sprintf("/templates/%d/versions", templateID)).WithContext(a.ctx).JSONBody(body).Decode(&out); err != nil {
		return nil, apiError(err)
	}
	return &out.Data, nil
}

func (a *API) ListVersions(templateID uint) ([]Version, error) {
	var out envelope[[]Version]
	if err := a.c.Get(fmt.Sprintf("/templates/%d/versions", templateID)).WithContext(a.ctx).Decode(&out); err != nil {
		return nil, apiError(err)
	}
	return out.Data, nil
}

func (a *API) DeleteVersion(templateID, versionID uint) error {
	return a.send(a.c.Delete(fmt.Sprintf("/templates/%d/versions/%d", templateID, versionID)))
}

func (a *API) CreateLocalization(templateID, versionID uint, l ExportLocalization) error {
	return a.send(a.c.Post(fmt.Sprintf("/templates/%d/versions/%d/localizations", templateID, versionID)).JSONBody(l))
}

func (a *API) ActivateVersion(templateID, versionID uint) error {
	return a.send(a.c.Post(fmt.Sprintf("/templates/%d/activate/%d", templateID, versionID)))
}

func (a *API) CreateStyleSheet(name, css string) (*StyleSheet, error) {
	var out envelope[StyleSheet]
	body := map[string]string{"name": name, "css": css}
	if err := a.c.Post("/stylesheets").WithContext(a.ctx).JSONBody(body).Decode(&out); err != nil {
		return nil, apiError(err)
	}
	return &out.Data, nil
}

func (a *API) UpdateStyleSheet(s StyleSheet, css string) error {
	body := map[string]string{"name": s.Name, "display_name": s.DisplayName, "css": css}
	return a.send(a.c.Put(fmt.Sprintf("/stylesheets/%d", s.ID)).JSONBody(body))
}

func (a *API) send(rb *client.RequestBuilder) error {
	resp, err := rb.WithContext(a.ctx).Send()
	if err != nil {
		return err
	}
	return apiError(resp.Error())
}

// apiError turns the server's JSON error body into a short message.
func apiError(err error) error {
	var he *client.HTTPError
	if !errors.As(err, &he) {
		return err
	}
	var body struct {
		Message string `json:"message"`
		Error   struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(he.Body, &body)
	msg := body.Error.Message
	if msg == "" {
		msg = body.Message
	}
	if msg == "" {
		msg = http.StatusText(he.StatusCode)
	}
	switch he.StatusCode {
	case http.StatusUnauthorized:
		msg += " (check the API key)"
	case http.StatusForbidden:
		msg += " (the API key needs edit rights on this workspace)"
	}
	return fmt.Errorf("%s %s: %d %s", he.Method, he.URL, he.StatusCode, msg)
}
