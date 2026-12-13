// SPDX-License-Identifier: Apache-2.0

package postatpl

import "testing"

// The release archives ship examples/, so a broken example must fail the release.
func TestExamplesAreValid(t *testing.T) {
	p, err := LoadProject("examples")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Templates) != 3 || len(p.StyleSheets) != 1 {
		t.Fatalf("got %d templates and %d stylesheets, want 3 and 1", len(p.Templates), len(p.StyleSheets))
	}
	for _, tpl := range p.Templates {
		if s := tpl.Meta.Stylesheet; s != "" && p.StyleSheets[s] == "" {
			t.Errorf("%s: stylesheet %q is not in examples/stylesheets", tpl.Name, s)
		}
	}
}
