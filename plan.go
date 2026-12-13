// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
)

type Action string

const (
	ActCreate    Action = "create"
	ActUpdate    Action = "update"
	ActUnchanged Action = "unchanged"
	ActBlocked   Action = "blocked"
)

type StyleSheetChange struct {
	Name   string
	Action Action
	CSS    string
	Server *StyleSheet
}

type TemplateChange struct {
	Local      *LocalTemplate
	Server     *Template
	Action     Action
	Meta       *templateUpdate
	MetaNotes  []string
	NewVersion bool
	// ActivateDraft is the number of an existing draft version that already matches the folder.
	ActivateDraft int
	Notes         []string
	Reason        string
}

type Plan struct {
	StyleSheets  []StyleSheetChange
	Templates    []TemplateChange
	ServerOnly   []string
	serverSheets map[string]StyleSheet
}

func (p *Plan) Changes() int {
	n := 0
	for _, s := range p.StyleSheets {
		if s.Action != ActUnchanged {
			n++
		}
	}
	for _, t := range p.Templates {
		if t.Action == ActCreate || t.Action == ActUpdate {
			n++
		}
	}
	return n
}

func (p *Plan) Blocked() int {
	n := 0
	for _, t := range p.Templates {
		if t.Action == ActBlocked {
			n++
		}
	}
	return n
}

type planOptions struct {
	Names []string
	Force bool
	Draft bool
}

func buildPlan(api *API, proj *Project, opts planOptions) (*Plan, error) {
	templates := proj.Templates
	if len(opts.Names) > 0 {
		templates = nil
		for _, n := range opts.Names {
			t := proj.Template(n)
			if t == nil {
				return nil, fmt.Errorf("no template folder %q in %s", n, proj.Dir)
			}
			templates = append(templates, t)
		}
	}

	sheets, err := api.ListStyleSheets()
	if err != nil {
		return nil, err
	}
	plan := &Plan{serverSheets: map[string]StyleSheet{}}
	for _, s := range sheets {
		plan.serverSheets[s.Name] = s
	}

	wanted := map[string]bool{}
	for _, t := range templates {
		if s := t.Meta.Stylesheet; s != "" {
			if _, local := proj.StyleSheets[s]; !local {
				if _, remote := plan.serverSheets[s]; !remote {
					return nil, fmt.Errorf("%s: stylesheet %q is neither in %s/ nor on the server", t.Name, s, styleSheetsDir)
				}
			}
			wanted[s] = true
		}
	}
	for _, name := range sortedKeys(proj.StyleSheets) {
		if len(opts.Names) > 0 && !wanted[name] {
			continue
		}
		css := proj.StyleSheets[name]
		ch := StyleSheetChange{Name: name, CSS: css, Action: ActCreate}
		if s, ok := plan.serverSheets[name]; ok {
			ch.Server = &s
			ch.Action = ActUnchanged
			if normText(s.CSS) != normText(css) {
				ch.Action = ActUpdate
			}
		}
		plan.StyleSheets = append(plan.StyleSheets, ch)
	}

	remote, err := api.ListTemplates()
	if err != nil {
		return nil, err
	}
	byName := map[string]Template{}
	for _, t := range remote {
		byName[t.Name] = t
	}
	for _, t := range templates {
		srv, ok := byName[t.Name]
		if !ok {
			plan.Templates = append(plan.Templates, TemplateChange{Local: t, Action: ActCreate, Notes: []string{strings.Join(t.Languages(), ", ")}})
			continue
		}
		exp, err := api.ExportTemplate(srv.ID)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.Name, err)
		}
		ch := diffTemplate(t, exp)
		ch.Server = &srv
		if ch.Action == ActBlocked && opts.Force {
			ch.Action = ActUpdate
		}
		if opts.Draft && ch.ActivateDraft > 0 && ch.Meta == nil {
			ch.Action = ActUnchanged
		}
		plan.Templates = append(plan.Templates, ch)
	}
	if len(opts.Names) == 0 {
		for _, t := range remote {
			if proj.Template(t.Name) == nil {
				plan.ServerOnly = append(plan.ServerOnly, t.Name)
			}
		}
		sort.Strings(plan.ServerOnly)
	}
	return plan, nil
}

// diffTemplate compares a folder with the template's active version on the server.
func diffTemplate(t *LocalTemplate, e *TemplateExport) TemplateChange {
	ch := TemplateChange{Local: t, Action: ActUnchanged}
	u := templateUpdate{}
	wantDisplay := firstNonEmpty(t.Meta.DisplayName, t.Name)
	if e.DisplayName != wantDisplay {
		u.DisplayName = wantDisplay
		ch.MetaNotes = append(ch.MetaNotes, "display_name")
	}
	if normText(e.Description) != normText(t.Meta.Description) {
		d := t.Meta.Description
		u.Description = &d
		ch.MetaNotes = append(ch.MetaNotes, "description")
	}
	if d := t.Meta.DefaultLanguage; d != "" && d != e.DefaultLanguage {
		u.DefaultLanguage = d
		ch.MetaNotes = append(ch.MetaNotes, "default_language")
	}
	// Always sent: the server resets sample data to {} when an update leaves it out.
	sample := firstNonEmpty(t.SampleData, "{}")
	u.SampleData = &sample
	if !sameJSON(e.EffectiveSampleData(), t.SampleData) {
		ch.MetaNotes = append(ch.MetaNotes, "sample data")
	}
	if len(ch.MetaNotes) > 0 {
		ch.Meta = &u
		ch.Action = ActUpdate
	}

	v := e.Active()
	if v == nil {
		ch.NewVersion = true
		ch.Notes = []string{"no version on the server"}
		ch.Action = ActUpdate
		return ch
	}
	var builder bool
	ch.Notes, builder = versionNotes(t, v)
	if len(ch.Notes) > 0 {
		ch.NewVersion = true
		ch.Action = ActUpdate
		if builder {
			ch.Action = ActBlocked
			ch.Reason = "edited with the visual builder on the server; pushing HTML would detach it (use --force)"
			return ch
		}
		if d := matchingDraft(t, e, v); d != nil {
			ch.NewVersion = false
			ch.ActivateDraft = d.Version
		}
	}
	return ch
}

// matchingDraft finds the newest inactive version, newer than the active one, whose content equals the folder.
func matchingDraft(t *LocalTemplate, e *TemplateExport, active *ExportVersion) *ExportVersion {
	var best *ExportVersion
	for i := range e.Versions {
		v := &e.Versions[i]
		if v.IsActive || v.Version < active.Version || (best != nil && v.Version < best.Version) {
			continue
		}
		if notes, _ := versionNotes(t, v); len(notes) == 0 {
			best = v
		}
	}
	return best
}

// versionNotes lists how a server version differs from the folder, and whether the visual builder made it.
func versionNotes(t *LocalTemplate, v *ExportVersion) ([]string, bool) {
	var notes []string
	server := map[string]ExportLocalization{}
	builder := false
	for _, l := range v.Localizations {
		server[l.Language] = l
		builder = builder || l.BuilderJSON != ""
	}
	for _, lang := range t.Languages() {
		l := t.Localizations[lang]
		s, ok := server[lang]
		if !ok {
			notes = append(notes, "+"+lang)
			continue
		}
		var parts []string
		if normText(s.SubjectTemplate) != normText(l.Subject) {
			parts = append(parts, "subject")
		}
		if normText(s.HTMLTemplate) != normText(l.HTML) {
			parts = append(parts, "html")
		}
		if normText(s.TextTemplate) != normText(l.Text) {
			parts = append(parts, "text")
		}
		if len(parts) > 0 {
			notes = append(notes, "~"+lang+" "+strings.Join(parts, "+"))
		}
	}
	for _, lang := range sortedKeys(server) {
		if t.Localizations[lang] == nil {
			notes = append(notes, "-"+lang)
		}
	}
	serverSheet := ""
	if v.StyleSheet != nil {
		serverSheet = v.StyleSheet.Name
	}
	if serverSheet != t.Meta.Stylesheet {
		notes = append(notes, fmt.Sprintf("stylesheet %s -> %s", orNone(serverSheet), orNone(t.Meta.Stylesheet)))
	}
	return notes, builder
}

func printPlan(w io.Writer, p *Plan) {
	if len(p.StyleSheets) > 0 {
		fmt.Fprintln(w, "Stylesheets")
		for _, s := range p.StyleSheets {
			note := ""
			if s.Action == ActUpdate {
				note = "css changed; every template version using it changes too"
			}
			fmt.Fprintf(w, "  %s %-28s %s\n", symbol(s.Action), s.Name, joinNonEmpty(string(s.Action), note))
		}
	}
	if len(p.Templates) > 0 {
		fmt.Fprintln(w, "Templates")
		for _, t := range p.Templates {
			var parts []string
			switch t.Action {
			case ActCreate:
				parts = append(parts, "create ("+strings.Join(t.Notes, "")+")")
			case ActBlocked:
				parts = append(parts, "blocked: "+t.Reason, "changes: "+strings.Join(t.Notes, ", "))
			case ActUnchanged:
				parts = append(parts, "unchanged")
			default:
				if t.ActivateDraft > 0 {
					parts = append(parts, fmt.Sprintf("activate draft v%d: %s", t.ActivateDraft, strings.Join(t.Notes, ", ")))
				}
				if t.NewVersion {
					parts = append(parts, "new version: "+strings.Join(t.Notes, ", "))
				}
				if len(t.MetaNotes) > 0 {
					parts = append(parts, "update "+strings.Join(t.MetaNotes, ", "))
				}
			}
			fmt.Fprintf(w, "  %s %-28s %s\n", symbol(t.Action), t.Local.Name, strings.Join(parts, "; "))
		}
	}
	if len(p.ServerOnly) > 0 {
		fmt.Fprintf(w, "\nOn the server only (left alone): %s\n", strings.Join(p.ServerOnly, ", "))
	}
	fmt.Fprintf(w, "\n%d change(s)", p.Changes())
	if b := p.Blocked(); b > 0 {
		fmt.Fprintf(w, ", %d blocked", b)
	}
	fmt.Fprintln(w)
}

func symbol(a Action) string {
	switch a {
	case ActCreate:
		return "+"
	case ActUpdate:
		return "~"
	case ActBlocked:
		return "!"
	}
	return "="
}

// normText ignores line-ending style and trailing whitespace, which editors change freely.
func normText(s string) string {
	return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), " \t\n")
}

func sameJSON(a, b string) bool {
	parse := func(s string) any {
		s = strings.TrimSpace(s)
		if s == "" || s == "null" {
			s = "{}"
		}
		var v any
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			return s
		}
		return v
	}
	return reflect.DeepEqual(parse(a), parse(b))
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

func joinNonEmpty(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ": ")
}
