// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"io"
)

type pushOptions struct {
	Draft bool
}

// applyPlan pushes stylesheets first so templates can reference them, then each template on its own.
func applyPlan(w io.Writer, api *API, p *Plan, opts pushOptions) error {
	sheetIDs := map[string]uint{}
	for name, s := range p.serverSheets {
		sheetIDs[name] = s.ID
	}
	for _, s := range p.StyleSheets {
		switch s.Action {
		case ActCreate:
			created, err := api.CreateStyleSheet(s.Name, s.CSS)
			if err != nil {
				return fmt.Errorf("stylesheet %s: %w", s.Name, err)
			}
			sheetIDs[s.Name] = created.ID
			fmt.Fprintf(w, "+ stylesheet %s\n", s.Name)
		case ActUpdate:
			if err := api.UpdateStyleSheet(*s.Server, s.CSS); err != nil {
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
			err = updateTemplate(api, t, sheetIDs, opts)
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
func createTemplate(api *API, t *LocalTemplate, opts pushOptions) error {
	sample := firstNonEmpty(t.SampleData, "{}")
	v := ExportVersion{SampleData: sample, IsActive: !opts.Draft}
	if t.Meta.Stylesheet != "" {
		v.StyleSheet = &ExportStyleSheet{Name: t.Meta.Stylesheet}
	}
	v.Localizations = exportLocalizations(t)
	_, err := api.ImportTemplate(&TemplateExport{
		Name:            t.Name,
		DisplayName:     firstNonEmpty(t.Meta.DisplayName, t.Name),
		Description:     t.Meta.Description,
		DefaultLanguage: t.Meta.DefaultLanguage,
		SampleData:      sample,
		Versions:        []ExportVersion{v},
	})
	return err
}

func updateTemplate(api *API, ch TemplateChange, sheetIDs map[string]uint, opts pushOptions) error {
	t, id := ch.Local, ch.Server.ID
	if ch.Meta != nil {
		if err := api.UpdateTemplate(id, *ch.Meta); err != nil {
			return err
		}
	}
	if ch.ActivateDraft > 0 && !opts.Draft {
		return activateDraft(api, id, ch.ActivateDraft)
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
	v, err := api.CreateVersion(id, sheetID, firstNonEmpty(t.SampleData, "{}"))
	if err != nil {
		return err
	}
	for _, l := range exportLocalizations(t) {
		if err := api.CreateLocalization(id, v.ID, l); err != nil {
			if derr := api.DeleteVersion(id, v.ID); derr != nil {
				return fmt.Errorf("%s: %w (and the half-built version %d could not be removed: %v)", l.Language, err, v.Version, derr)
			}
			return fmt.Errorf("%s: %w", l.Language, err)
		}
	}
	if opts.Draft {
		return nil
	}
	return api.ActivateVersion(id, v.ID)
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

func activateDraft(api *API, templateID uint, number int) error {
	versions, err := api.ListVersions(templateID)
	if err != nil {
		return err
	}
	for _, v := range versions {
		if v.Version == number {
			return api.ActivateVersion(templateID, v.ID)
		}
	}
	return fmt.Errorf("draft v%d is gone from the server; run push again", number)
}
