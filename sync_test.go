// SPDX-License-Identifier: Apache-2.0

package postatpl

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
)

const docVector = "v1:2dcfefc7c241951e65ec88cbc67e691c5945f98a58e888296333672998ffae59"

func vectorTemplate() *LocalTemplate {
	return &LocalTemplate{
		Name: "welcome",
		Meta: TemplateMeta{Stylesheet: "brand"},
		Localizations: map[string]*Localization{
			"fr": {Language: "fr", Subject: "Bonjour {{name}}", HTML: "<p>Bonjour</p>"},
			"en": {Language: "en", Subject: "Hello {{name}}", HTML: "<p>Hi {{name}}</p>\r\n\n", Text: "Hi {{name}}  "},
		},
	}
}

func TestContentHashMatchesSpecVector(t *testing.T) {
	if got := vectorTemplate().ContentHash(); got != docVector {
		t.Fatalf("hash = %s, want %s", got, docVector)
	}
	empty := &LocalTemplate{Name: "x", Localizations: map[string]*Localization{}}
	if got, want := empty.ContentHash(), "v1:795f95226003ab9e5ef40e00ae0c846ec40f6670b7edd70738f19c9828afe979"; got != want {
		t.Fatalf("empty hash = %s, want %s", got, want)
	}
}

// fakePosta serves one template, the vector's, and counts what the client asks for.
type fakePosta struct {
	list    Template
	builder bool
	// conflicts is how many activations to refuse with 409 before accepting one.
	conflicts atomic.Int32
	exports   atomic.Int32
	writes    atomic.Int32
	deletes   atomic.Int32
	expected  []string
}

func (f *fakePosta) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/workspaces/current")
	reply := func(data any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data, "pageable": map[string]int{"total_pages": 1}})
	}
	switch {
	case strings.Contains(path, "/activate/"):
		f.writes.Add(1)
		f.expected = append(f.expected, r.URL.Query().Get("expected_active_hash"))
		if f.conflicts.Load() > 0 {
			f.conflicts.Add(-1)
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": map[string]string{"message": "the active version changed"}})
			return
		}
		reply(map[string]any{"id": 7})
	case r.Method == http.MethodDelete:
		f.deletes.Add(1)
		reply(map[string]any{})
	case r.Method != http.MethodGet:
		f.writes.Add(1)
		reply(map[string]any{"id": 99, "version": 2})
	case path == "/stylesheets":
		reply([]StyleSheet{{ID: 1, Name: "brand", CSS: "p{}"}})
	case path == "/templates":
		reply([]Template{f.list})
	case strings.HasSuffix(path, "/export"):
		f.exports.Add(1)
		v := vectorTemplate()
		locs := exportLocalizations(v)
		if f.builder {
			locs[0].BuilderJSON = "{}"
		}
		reply(TemplateExport{
			Name: v.Name, DisplayName: v.Name, DefaultLanguage: "en", SampleData: "{}",
			Versions: []ExportVersion{{Version: 1, IsActive: true, SampleData: "{}", StyleSheet: &ExportStyleSheet{Name: "brand"}, Localizations: locs}},
		})
	default:
		http.NotFound(w, r)
	}
}

func newFake(t *testing.T, list Template) (*fakePosta, *Client) {
	f := &fakePosta{list: list}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, NewClient(Profile{URL: srv.URL, APIKey: "k"})
}

func project(t *LocalTemplate) *Project {
	return &Project{Dir: ".", Templates: []*LocalTemplate{t}, StyleSheets: map[string]string{"brand": "p{}"}}
}

func TestPlanSkipsExportWhenHashMatches(t *testing.T) {
	base := Template{ID: 7, Name: "welcome", DisplayName: "welcome", DefaultLanguage: "en", SampleData: "{}", ActiveContentHash: docVector}
	cases := []struct {
		name        string
		edit        func(*Template, *LocalTemplate)
		wantExports int32
	}{
		{"hash matches", func(*Template, *LocalTemplate) {}, 0},
		{"server without hashes", func(s *Template, _ *LocalTemplate) { s.ActiveContentHash = "" }, 1},
		{"unknown hash version", func(s *Template, _ *LocalTemplate) { s.ActiveContentHash = "v2:" + docVector[3:] }, 1},
		{"content differs", func(_ *Template, l *LocalTemplate) { l.Localizations["fr"].Text = "Bonjour" }, 1},
		{"description differs", func(_ *Template, l *LocalTemplate) { l.Meta.Description = "new" }, 1},
		{"sample data differs", func(_ *Template, l *LocalTemplate) { l.SampleData = `{"name":"Ada"}` }, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, local := base, vectorTemplate()
			tc.edit(&srv, local)
			f, c := newFake(t, srv)
			plan, err := c.Plan(context.Background(), project(local), PlanOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if got := f.exports.Load(); got != tc.wantExports {
				t.Fatalf("exports = %d, want %d", got, tc.wantExports)
			}
			if tc.wantExports == 0 && plan.Changes() != 0 {
				t.Fatalf("fast path planned %d change(s)", plan.Changes())
			}
		})
	}
}

func TestSyncPushesNothingWhenUnchanged(t *testing.T) {
	f, c := newFake(t, Template{ID: 7, Name: "welcome", DisplayName: "welcome", DefaultLanguage: "en", SampleData: "{}", ActiveContentHash: docVector})
	var out strings.Builder
	if _, err := c.Sync(context.Background(), project(vectorTemplate()), SyncOptions{Output: &out}); err != nil {
		t.Fatal(err)
	}
	if f.writes.Load() != 0 || f.exports.Load() != 0 || out.Len() != 0 {
		t.Fatalf("writes=%d exports=%d output=%q", f.writes.Load(), f.exports.Load(), out.String())
	}
}

func TestSyncReportsBlocked(t *testing.T) {
	f, c := newFake(t, Template{ID: 7, Name: "welcome", DisplayName: "welcome", DefaultLanguage: "en", SampleData: "{}"})
	f.builder = true
	local := vectorTemplate()
	local.Localizations["fr"].Text = "Bonjour"
	plan, err := c.Sync(context.Background(), project(local), SyncOptions{})
	if !errors.Is(err, ErrBlocked) {
		t.Fatalf("err = %v, want ErrBlocked", err)
	}
	if plan == nil || plan.Blocked() != 1 || f.writes.Load() != 0 {
		t.Fatalf("blocked=%d writes=%d", plan.Blocked(), f.writes.Load())
	}
}

func TestLoadProjectFS(t *testing.T) {
	fsys := fstest.MapFS{
		"stylesheets/brand.css": {Data: []byte("p{}")},
		"welcome/template.yaml": {Data: []byte("stylesheet: brand\n")},
		"welcome/en.html":       {Data: []byte("---\nsubject: Hello {{name}}\n---\n<p>Hi {{name}}</p>\n")},
		"welcome/en.txt":        {Data: []byte("Hi {{name}}\n")},
		"welcome/fr.html":       {Data: []byte("---\nsubject: Bonjour {{name}}\n---\n<p>Bonjour</p>")},
	}
	proj, err := LoadProjectFS(fsys)
	if err != nil {
		t.Fatal(err)
	}
	w := proj.Template("welcome")
	if w == nil || proj.StyleSheets["brand"] != "p{}" {
		t.Fatalf("loaded %+v", proj)
	}
	if got := w.ContentHash(); got != docVector {
		t.Fatalf("hash = %s, want %s", got, docVector)
	}
}

func TestSyncRetriesAfterActivationConflict(t *testing.T) {
	f, c := newFake(t, Template{ID: 7, Name: "welcome", DisplayName: "welcome", DefaultLanguage: "en", SampleData: "{}", ActiveVersionID: new(uint), ActiveContentHash: docVector})
	f.conflicts.Store(1)
	local := vectorTemplate()
	local.Localizations["fr"].Text = "Bonjour"
	if _, err := c.Sync(context.Background(), project(local), SyncOptions{}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(f.expected) != 2 || f.expected[0] != docVector || f.expected[1] != docVector {
		t.Fatalf("expected_active_hash sent: %q", f.expected)
	}
	if f.deletes.Load() != 1 {
		t.Fatalf("deletes = %d, want the refused version removed", f.deletes.Load())
	}
}

func TestPushReportsConflict(t *testing.T) {
	f, c := newFake(t, Template{ID: 7, Name: "welcome", DisplayName: "welcome", DefaultLanguage: "en", SampleData: "{}"})
	f.conflicts.Store(1)
	local := vectorTemplate()
	local.Localizations["fr"].Text = "Bonjour"
	plan, err := c.Plan(context.Background(), project(local), PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Push(context.Background(), plan, PushOptions{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
	if len(f.expected) != 1 || f.expected[0] != "none" {
		t.Fatalf("expected_active_hash sent: %q", f.expected)
	}
}
