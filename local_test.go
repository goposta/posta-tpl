// SPDX-License-Identifier: Apache-2.0

package postatpl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, c := range files {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSplitFrontMatter(t *testing.T) {
	cases := []struct {
		in, subject, body string
		wantErr           bool
	}{
		{"<p>x</p>", "", "<p>x</p>", false},
		{"---\nsubject: Hi {{name}}\n---\n<p>x</p>", "Hi {{name}}", "<p>x</p>", false},
		{"---\r\nsubject: Hi\r\n---\r\n\r\n<p>x</p>\r\n", "Hi", "<p>x</p>\n", false},
		{"---\nsubject: Hi\n---", "Hi", "", false},
		{"---\nsubject: Hi\n<p>x</p>", "", "", true},
		{"---\ntitle: Hi\n---\nx", "", "", true},
	}
	for _, c := range cases {
		fm, body, err := splitFrontMatter(c.in)
		if (err != nil) != c.wantErr {
			t.Fatalf("%q: err = %v", c.in, err)
		}
		if err == nil && (fm.Subject != c.subject || body != c.body) {
			t.Errorf("%q: got (%q, %q)", c.in, fm.Subject, body)
		}
	}
}

func TestLoadProject(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"posta.yaml":                  "profiles: {}\n",
		"stylesheets/brand.css":       "p{color:red}",
		"welcome-email/template.yaml": "display_name: Welcome\ndefault_language: en\nstylesheet: brand\n",
		"welcome-email/sample.json":   `{"name":"Ada"}`,
		"welcome-email/en.html":       "---\nsubject: Welcome {{name}}\n---\n<p>Hi</p>\n",
		"welcome-email/en.txt":        "Hi\n",
		"welcome-email/fr.txt":        "---\nsubject: Bienvenue {{name}}\n---\nSalut\n",
		"password-reset/pt-BR.html":   "---\nsubject: Redefinir\n---\n<p>x</p>",
		"password-reset/README.md":    "notes",
		"password-reset/.DS_Store":    "",
	})
	p, err := LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Templates) != 2 || p.StyleSheets["brand"] != "p{color:red}" {
		t.Fatalf("templates=%d sheets=%v", len(p.Templates), p.StyleSheets)
	}
	w := p.Template("welcome-email")
	if got := strings.Join(w.Languages(), ","); got != "en,fr" {
		t.Fatalf("languages = %s", got)
	}
	en, fr := w.Localizations["en"], w.Localizations["fr"]
	if en.Subject != "Welcome {{name}}" || en.HTML != "<p>Hi</p>\n" || en.Text != "Hi\n" {
		t.Errorf("en = %+v", en)
	}
	if fr.Subject != "Bienvenue {{name}}" || fr.HTML != "" || fr.Text != "Salut\n" {
		t.Errorf("fr = %+v", fr)
	}
	if w.Meta.Stylesheet != "brand" || w.Meta.DisplayName != "Welcome" {
		t.Errorf("meta = %+v", w.Meta)
	}
}

func TestLoadProjectReportsAllProblems(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"Welcome Email/en.html":  "---\nsubject: x\n---\n",
		"no-subject/en.html":     "<p>x</p>",
		"typo/en.htm":            "x",
		"typo/en.html":           "---\nsubject: x\n---\n",
		"bad-meta/template.yaml": "dispaly_name: x\n",
		"bad-meta/en.txt":        "---\nsubject: x\n---\n",
		"bad-lang/template.yaml": "default_language: de\n",
		"bad-lang/en.txt":        "---\nsubject: x\n---\n",
		"mismatch/en.html":       "---\nsubject: a\n---\n",
		"mismatch/en.txt":        "---\nsubject: b\n---\n",
		"empty/template.yaml":    "",
		"partials/header.html":   "x",
		"stylesheets/Brand.css":  "x",
	})
	_, err := LoadProject(dir)
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, want := range []string{
		"Welcome Email/: folder name",
		"no-subject/en.html: missing subject",
		"typo/en.htm: unexpected file",
		"bad-meta/template.yaml: yaml",
		"bad-lang/template.yaml: default_language \"de\"",
		"subject differs",
		"empty/: no <lang>.html",
		"partials/: reserved",
		"stylesheets/Brand.css",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in:\n%v", want, err)
		}
	}
}

func TestWriteTemplateRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "order-shipped")
	e := &TemplateExport{
		Name:            "order-shipped",
		DisplayName:     "Order shipped",
		Description:     "Sent when the parcel leaves",
		DefaultLanguage: "en",
		SampleData:      `{"order":42}`,
		Versions: []ExportVersion{
			{Version: 1, Localizations: []ExportLocalization{{Language: "en", SubjectTemplate: "old"}}},
			{
				Version: 2, IsActive: true, SampleData: `{"order":42}`,
				StyleSheet: &ExportStyleSheet{Name: "brand", CSS: "p{}"},
				Localizations: []ExportLocalization{
					{Language: "en", SubjectTemplate: "{{order}} shipped: \"now\"", HTMLTemplate: "<p>{{order}}</p>", TextTemplate: "{{order}}"},
					{Language: "fr", SubjectTemplate: "Expédiée", TextTemplate: "Commande {{order}}"},
				},
			},
		},
	}
	writeFiles(t, dir, map[string]string{"de.html": "stale", "notes.md": "kept? no: unexpected"})
	if err := os.Remove(filepath.Join(dir, "notes.md")); err != nil {
		t.Fatal(err)
	}
	if err := writeTemplate(dir, e); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "de.html")); !os.IsNotExist(err) {
		t.Error("stale de.html was not removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "fr.html")); !os.IsNotExist(err) {
		t.Error("fr.html written for a text-only localization")
	}
	local, errs := loadTemplate(os.DirFS(filepath.Dir(dir)), filepath.Base(dir))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if ch := diffTemplate(local, e); ch.Action != ActUnchanged {
		t.Fatalf("round trip differs: %+v %v", ch.Notes, ch.MetaNotes)
	}
}
