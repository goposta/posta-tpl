// SPDX-License-Identifier: Apache-2.0

package postatpl

import (
	"strings"
	"testing"
)

func serverExport() *TemplateExport {
	return &TemplateExport{
		Name: "welcome", DisplayName: "welcome", DefaultLanguage: "en", SampleData: "{}",
		Versions: []ExportVersion{{
			Version: 3, IsActive: true,
			StyleSheet: &ExportStyleSheet{Name: "brand"},
			Localizations: []ExportLocalization{
				{Language: "en", SubjectTemplate: "Hi", HTMLTemplate: "<p>Hi</p>"},
				{Language: "de", SubjectTemplate: "Hallo", HTMLTemplate: "<p>Hallo</p>"},
			},
		}},
	}
}

func localTemplate() *LocalTemplate {
	return &LocalTemplate{
		Name: "welcome",
		Meta: TemplateMeta{Stylesheet: "brand"},
		Localizations: map[string]*Localization{
			"en": {Language: "en", Subject: "Hi", HTML: "<p>Hi</p>\r\n"},
			"de": {Language: "de", Subject: "Hallo", HTML: "<p>Hallo</p>"},
		},
	}
}

func TestDiffUnchangedIgnoresWhitespaceAndJSONFormatting(t *testing.T) {
	l := localTemplate()
	l.SampleData = "{ }\n"
	if ch := diffTemplate(l, serverExport()); ch.Action != ActUnchanged {
		t.Fatalf("got %s: %v %v", ch.Action, ch.Notes, ch.MetaNotes)
	}
}

func TestDiffContentChanges(t *testing.T) {
	l := localTemplate()
	l.Localizations["en"].Subject = "Hello"
	delete(l.Localizations, "de")
	l.Localizations["fr"] = &Localization{Language: "fr", Subject: "Salut"}
	l.Meta.Stylesheet = ""
	ch := diffTemplate(l, serverExport())
	if ch.Action != ActUpdate || !ch.NewVersion || ch.meta != nil {
		t.Fatalf("got %+v", ch)
	}
	got := strings.Join(ch.Notes, ", ")
	if got != "~en subject, +fr, -de, stylesheet brand -> (none)" {
		t.Errorf("notes = %s", got)
	}
}

func TestDiffMetadataOnly(t *testing.T) {
	l := localTemplate()
	l.Meta.DisplayName = "Welcome"
	l.Meta.Description = "First mail"
	l.SampleData = `{"name":"Ada"}`
	ch := diffTemplate(l, serverExport())
	if ch.Action != ActUpdate || ch.NewVersion || ch.meta == nil {
		t.Fatalf("got %+v", ch)
	}
	if ch.meta.DisplayName != "Welcome" || *ch.meta.Description != "First mail" || *ch.meta.SampleData != `{"name":"Ada"}` {
		t.Errorf("meta = %+v", ch.meta)
	}
}

func TestDiffBlocksBuilderTemplates(t *testing.T) {
	e := serverExport()
	e.Versions[0].Localizations[0].BuilderJSON = `{"blocks":[]}`
	l := localTemplate()
	if ch := diffTemplate(l, e); ch.Action != ActUnchanged {
		t.Fatalf("unchanged builder template should not block, got %s", ch.Action)
	}
	l.Localizations["en"].HTML = "<p>edited</p>"
	if ch := diffTemplate(l, e); ch.Action != ActBlocked {
		t.Fatalf("got %s", ch.Action)
	}
}

func TestDiffNoVersion(t *testing.T) {
	e := serverExport()
	e.Versions = nil
	if ch := diffTemplate(localTemplate(), e); !ch.NewVersion {
		t.Fatal("expected a new version")
	}
}

func TestDiffActivatesMatchingDraft(t *testing.T) {
	e := serverExport()
	draft := e.Versions[0]
	draft.Version, draft.IsActive = 5, false
	draft.Localizations = []ExportLocalization{{Language: "en", SubjectTemplate: "Hello", HTMLTemplate: "<p>Hi</p>"}}
	older := draft
	older.Version = 2
	e.Versions = append(e.Versions, draft, older)
	l := localTemplate()
	l.Localizations["en"].Subject = "Hello"
	delete(l.Localizations, "de")
	ch := diffTemplate(l, e)
	if ch.Action != ActUpdate || ch.NewVersion || ch.ActivateDraft != 5 {
		t.Fatalf("got %+v", ch)
	}
	l.Localizations["en"].Text = "changed"
	if ch := diffTemplate(l, e); !ch.NewVersion || ch.ActivateDraft != 0 {
		t.Fatalf("non-matching draft reused: %+v", ch)
	}
}

func TestEffectiveSampleData(t *testing.T) {
	e := serverExport()
	e.Versions[0].SampleData = `{"a":1}`
	if got := e.EffectiveSampleData(); got != `{"a":1}` {
		t.Errorf("got %s", got)
	}
	e.SampleData = `{"b":2}`
	if got := e.EffectiveSampleData(); got != `{"b":2}` {
		t.Errorf("got %s", got)
	}
}
