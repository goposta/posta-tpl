// SPDX-License-Identifier: Apache-2.0

package postatpl

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	metaFile       = "template.yaml"
	sampleFile     = "sample.json"
	styleSheetsDir = "stylesheets"
)

var (
	identifierPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	languagePattern   = regexp.MustCompile(`^[a-z]{2,3}(?:[-_][A-Za-z0-9]{2,4})?$`)
	// Reserved so partials and layouts can get their own folders later.
	reservedDirs = map[string]bool{styleSheetsDir: true, "partials": true, "layouts": true}
)

type TemplateMeta struct {
	DisplayName     string `yaml:"display_name,omitempty"`
	Description     string `yaml:"description,omitempty"`
	DefaultLanguage string `yaml:"default_language,omitempty"`
	Stylesheet      string `yaml:"stylesheet,omitempty"`
	Builder         bool   `yaml:"builder,omitempty"`
}

type Localization struct {
	Language string
	Subject  string
	HTML     string
	Text     string
}

type LocalTemplate struct {
	Name          string
	Dir           string
	Meta          TemplateMeta
	SampleData    string
	Localizations map[string]*Localization
}

func (t *LocalTemplate) Languages() []string {
	langs := make([]string, 0, len(t.Localizations))
	for l := range t.Localizations {
		langs = append(langs, l)
	}
	sort.Strings(langs)
	return langs
}

type Project struct {
	Dir         string
	Templates   []*LocalTemplate
	StyleSheets map[string]string
}

func (p *Project) Template(name string) *LocalTemplate {
	for _, t := range p.Templates {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// LoadProject reads and validates a template folder offline, reporting every problem at once.
func LoadProject(dir string) (*Project, error) {
	return loadProject(os.DirFS(dir), dir)
}

// LoadProjectFS is LoadProject for a file system whose root is the template folder, such as an embed.FS narrowed with fs.Sub.
func LoadProjectFS(fsys fs.FS) (*Project, error) {
	return loadProject(fsys, ".")
}

// loadProject reads fsys; dir only labels the project and its templates.
func loadProject(fsys fs.FS, dir string) (*Project, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	p := &Project{Dir: dir, StyleSheets: map[string]string{}}
	var errs []error
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		if name == styleSheetsDir {
			errs = append(errs, loadStyleSheets(fsys, name, p.StyleSheets)...)
			continue
		}
		if reservedDirs[name] {
			errs = append(errs, fmt.Errorf("%s/: reserved folder name, not supported yet", name))
			continue
		}
		t, terrs := loadTemplate(fsys, name)
		errs = append(errs, terrs...)
		if t != nil {
			t.Dir = filepath.Join(dir, name)
			p.Templates = append(p.Templates, t)
		}
	}
	for _, t := range p.Templates {
		if s := t.Meta.Stylesheet; s != "" && !identifierPattern.MatchString(s) {
			errs = append(errs, fmt.Errorf("%s/%s: stylesheet %q must be a stylesheet name like \"brand\"", t.Name, metaFile, s))
		}
	}
	return p, errors.Join(errs...)
}

func loadStyleSheets(fsys fs.FS, dir string, into map[string]string) []error {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return []error{err}
	}
	var errs []error
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		name, ok := strings.CutSuffix(e.Name(), ".css")
		if !ok || !identifierPattern.MatchString(name) {
			errs = append(errs, fmt.Errorf("%s/%s: expected <name>.css with a lowercase, hyphenated name", styleSheetsDir, e.Name()))
			continue
		}
		b, err := fs.ReadFile(fsys, path.Join(dir, e.Name()))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		into[name] = string(b)
	}
	return errs
}

func loadTemplate(fsys fs.FS, dir string) (*LocalTemplate, []error) {
	name := path.Base(dir)
	if !identifierPattern.MatchString(name) || len(name) > 63 {
		return nil, []error{fmt.Errorf("%s/: folder name must be the template name: lowercase letters, digits and hyphens, like \"welcome-email\"", name)}
	}
	t := &LocalTemplate{Name: name, Dir: dir, Localizations: map[string]*Localization{}}
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, []error{err}
	}
	var errs []error
	fail := func(file, format string, args ...any) {
		errs = append(errs, fmt.Errorf("%s/%s: %s", name, file, fmt.Sprintf(format, args...)))
	}
	subjects := map[string]map[string]string{}
	for _, e := range entries {
		file := e.Name()
		if e.IsDir() || strings.HasPrefix(file, ".") || strings.EqualFold(file, "README.md") {
			continue
		}
		b, err := fs.ReadFile(fsys, path.Join(dir, file))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		switch {
		case file == metaFile:
			dec := yaml.NewDecoder(bytes.NewReader(b))
			dec.KnownFields(true)
			if err := dec.Decode(&t.Meta); err != nil && !errors.Is(err, io.EOF) {
				fail(file, "%v", err)
			}
		case file == sampleFile:
			if !json.Valid(b) {
				fail(file, "not valid JSON")
			}
			t.SampleData = string(b)
		case strings.HasSuffix(file, ".html") || strings.HasSuffix(file, ".txt"):
			ext := path.Ext(file)
			lang := strings.TrimSuffix(file, ext)
			if !languagePattern.MatchString(lang) {
				fail(file, "expected <language>%s, like en%s or pt-BR%s", ext, ext, ext)
				continue
			}
			fm, body, err := splitFrontMatter(string(b))
			if err != nil {
				fail(file, "%v", err)
				continue
			}
			l := t.Localizations[lang]
			if l == nil {
				l = &Localization{Language: lang}
				t.Localizations[lang] = l
			}
			if ext == ".html" {
				l.HTML = body
			} else {
				l.Text = body
			}
			if fm.Subject != "" {
				if subjects[lang] == nil {
					subjects[lang] = map[string]string{}
				}
				subjects[lang][file] = fm.Subject
			}
		default:
			fail(file, "unexpected file; a template folder holds %s, %s, <lang>.html and <lang>.txt", metaFile, sampleFile)
		}
	}
	if len(t.Localizations) == 0 {
		errs = append(errs, fmt.Errorf("%s/: no <lang>.html or <lang>.txt file", name))
	}
	for _, lang := range t.Languages() {
		l := t.Localizations[lang]
		for file, s := range subjects[lang] {
			if l.Subject != "" && l.Subject != s {
				fail(file, "subject differs from the one in the other %s file", lang)
			}
			l.Subject = s
		}
		if l.Subject == "" {
			fail(lang+".html", "missing subject: start the file with ---\\nsubject: ...\\n---")
		}
	}
	if d := t.Meta.DefaultLanguage; d != "" && t.Localizations[d] == nil {
		fail(metaFile, "default_language %q has no %s.html or %s.txt", d, d, d)
	}
	return t, errs
}

type frontMatter struct {
	Subject string `yaml:"subject"`
}

// splitFrontMatter reads an optional leading "---" YAML block; the rest is the body, byte for byte.
func splitFrontMatter(s string) (frontMatter, string, error) {
	var fm frontMatter
	norm := strings.ReplaceAll(s, "\r\n", "\n")
	if !strings.HasPrefix(norm, "---\n") {
		return fm, s, nil
	}
	rest := norm[4:]
	end := strings.Index(rest, "\n---\n")
	var head, body string
	switch {
	case end >= 0:
		head, body = rest[:end], rest[end+5:]
	case strings.HasSuffix(rest, "\n---"):
		head = strings.TrimSuffix(rest, "\n---")
	default:
		return fm, "", errors.New("front matter starts with --- but never ends")
	}
	dec := yaml.NewDecoder(strings.NewReader(head))
	dec.KnownFields(true)
	if err := dec.Decode(&fm); err != nil && !errors.Is(err, io.EOF) {
		return fm, "", fmt.Errorf("front matter: %w", err)
	}
	return fm, strings.TrimPrefix(body, "\n"), nil
}

func joinFrontMatter(subject, body string) (string, error) {
	head, err := yaml.Marshal(frontMatter{Subject: subject})
	if err != nil {
		return "", err
	}
	return "---\n" + string(head) + "---\n" + body, nil
}

// writeTemplate lays out an exported template as a folder, removing language files the server no longer has.
func writeTemplate(dir string, e *TemplateExport) error {
	v := e.Active()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	meta := TemplateMeta{DefaultLanguage: e.DefaultLanguage}
	if e.DisplayName != "" && e.DisplayName != e.Name {
		meta.DisplayName = e.DisplayName
	}
	meta.Description = e.Description
	if v != nil && v.StyleSheet != nil {
		meta.Stylesheet = v.StyleSheet.Name
	}
	keep := map[string]bool{metaFile: true}
	if v != nil {
		for _, l := range v.Localizations {
			if l.BuilderJSON != "" {
				meta.Builder = true
			}
			html, text := l.HTMLTemplate, l.TextTemplate
			subjectIn := ".html"
			if html == "" {
				subjectIn = ".txt"
			}
			files := map[string]string{".html": html, ".txt": text}
			for ext, body := range files {
				if body == "" && ext != subjectIn {
					continue
				}
				if ext == subjectIn {
					var err error
					if body, err = joinFrontMatter(l.SubjectTemplate, body); err != nil {
						return err
					}
				}
				file := l.Language + ext
				keep[file] = true
				if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644); err != nil {
					return err
				}
			}
		}
		if sample := prettyJSON(e.EffectiveSampleData()); sample != "" {
			keep[sampleFile] = true
			if err := os.WriteFile(filepath.Join(dir, sampleFile), []byte(sample), 0o644); err != nil {
				return err
			}
		}
	}
	b, err := yaml.Marshal(meta)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, metaFile), b, 0o644); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, en := range entries {
		f := en.Name()
		stale := f == sampleFile || strings.HasSuffix(f, ".html") || strings.HasSuffix(f, ".txt")
		if !en.IsDir() && stale && !keep[f] {
			if err := os.Remove(filepath.Join(dir, f)); err != nil {
				return err
			}
		}
	}
	return nil
}

// prettyJSON indents JSON for files; empty objects are left out entirely.
func prettyJSON(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "{}" || s == "null" {
		return ""
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(s), "", "  "); err != nil {
		return s + "\n"
	}
	return buf.String() + "\n"
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
