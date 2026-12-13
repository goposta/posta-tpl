// SPDX-License-Identifier: Apache-2.0

package postatpl

import (
	"context"
	"errors"
	"fmt"
	"io"
)

type PushOptions struct {
	// Draft creates new versions without activating them.
	Draft bool
	// Output receives one line per change; nil discards them.
	Output io.Writer
}

// Push applies a plan: stylesheets first so templates can reference them, then each template on its own.
func (c *Client) Push(ctx context.Context, p *Plan, opts PushOptions) error {
	api := c.withContext(ctx)
	w := opts.Output
	if w == nil {
		w = io.Discard
	}
	sheetIDs := map[string]uint{}
	for name, s := range p.serverSheets {
		sheetIDs[name] = s.ID
	}
	for _, s := range p.StyleSheets {
		switch s.Action {
		case ActCreate:
			created, err := api.createStyleSheet(s.Name, s.CSS)
			if err != nil {
				return fmt.Errorf("stylesheet %s: %w", s.Name, err)
			}
			sheetIDs[s.Name] = created.ID
			fmt.Fprintf(w, "+ stylesheet %s\n", s.Name)
		case ActUpdate:
			if err := api.updateStyleSheet(*s.Server, s.CSS); err != nil {
				return fmt.Errorf("stylesheet %s: %w", s.Name, err)
			}
			fmt.Fprintf(w, "~ stylesheet %s\n", s.Name)
		}
	}

	var errs []error
	for _, t := range p.Templates {
		var err error
		switch t.Action {
		case ActCreate:
			err = createTemplate(api, t.Local, opts)
		case ActUpdate:
			err = applyTemplateUpdate(api, t, sheetIDs, opts)
		default:
			continue
		}
		if err != nil {
			fmt.Fprintf(w, "x %s: %v\n", t.Local.Name, err)
			errs = append(errs, fmt.Errorf("%s: %w", t.Local.Name, err))
			continue
		}
		fmt.Fprintf(w, "%s %s\n", symbol(t.Action), t.Local.Name)
	}
	return errors.Join(errs...)
}

// createTemplate uses the import endpoint, which creates template, version and localizations in one transaction.
func createTemplate(api *Client, t *LocalTemplate, opts PushOptions) error {
	sample := firstNonEmpty(t.SampleData, "{}")
	v := ExportVersion{SampleData: sample, IsActive: !opts.Draft}
	if t.Meta.Stylesheet != "" {
		v.StyleSheet = &ExportStyleSheet{Name: t.Meta.Stylesheet}
	}
	v.Localizations = exportLocalizations(t)
	_, err := api.importTemplate(&TemplateExport{
		Name:            t.Name,
		DisplayName:     firstNonEmpty(t.Meta.DisplayName, t.Name),
		Description:     t.Meta.Description,
		DefaultLanguage: t.Meta.DefaultLanguage,
		SampleData:      sample,
		Versions:        []ExportVersion{v},
	})
	return err
}

func applyTemplateUpdate(api *Client, ch TemplateChange, sheetIDs map[string]uint, opts PushOptions) error {
	t, id := ch.Local, ch.Server.ID
	if ch.meta != nil {
		if err := api.updateTemplate(id, *ch.meta); err != nil {
			return err
		}
	}
	if ch.ActivateDraft > 0 && !opts.Draft {
		return activateDraft(api, id, ch.ActivateDraft, ch.expectHash)
	}
	if !ch.NewVersion {
		return nil
	}
	var sheetID *uint
	if name := t.Meta.Stylesheet; name != "" {
		sid, ok := sheetIDs[name]
		if !ok {
			return fmt.Errorf("stylesheet %q not found on the server", name)
		}
		sheetID = &sid
	}
	v, err := api.createVersion(id, sheetID, firstNonEmpty(t.SampleData, "{}"))
	if err != nil {
		return err
	}
	for _, l := range exportLocalizations(t) {
		if err := api.createLocalization(id, v.ID, l); err != nil {
			if derr := api.deleteVersion(id, v.ID); derr != nil {
				return fmt.Errorf("%s: %w (and the half-built version %d could not be removed: %v)", l.Language, err, v.Version, derr)
			}
			return fmt.Errorf("%s: %w", l.Language, err)
		}
	}
	if opts.Draft {
		return nil
	}
	err = api.activateVersion(id, v.ID, ch.expectHash)
	if errors.Is(err, ErrConflict) {
		if derr := api.deleteVersion(id, v.ID); derr != nil {
			return fmt.Errorf("%w (and version %d could not be removed: %v)", err, v.Version, derr)
		}
	}
	return err
}

func exportLocalizations(t *LocalTemplate) []ExportLocalization {
	out := make([]ExportLocalization, 0, len(t.Localizations))
	for _, lang := range t.Languages() {
		l := t.Localizations[lang]
		out = append(out, ExportLocalization{
			Language:        lang,
			SubjectTemplate: l.Subject,
			HTMLTemplate:    l.HTML,
			TextTemplate:    l.Text,
		})
	}
	return out
}

func activateDraft(api *Client, templateID uint, number int, expectHash string) error {
	versions, err := api.listVersions(templateID)
	if err != nil {
		return err
	}
	for _, v := range versions {
		if v.Version == number {
			return api.activateVersion(templateID, v.ID, expectHash)
		}
	}
	return fmt.Errorf("draft v%d is gone from the server; run push again", number)
}
