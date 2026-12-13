// SPDX-License-Identifier: Apache-2.0

package postatpl

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type PullOptions struct {
	// Names limits the pull to these templates; empty means all.
	Names []string
	// Force overwrites local folders and stylesheets that differ from the server.
	Force bool
	// Output receives one line per template; nil discards them.
	Output io.Writer
}

// Pull writes server templates into dir, refusing to overwrite a folder with local edits unless forced.
func (c *Client) Pull(ctx context.Context, dir string, opts PullOptions) error {
	api := c.withContext(ctx)
	w := opts.Output
	if w == nil {
		w = io.Discard
	}
	remote, err := api.listTemplates()
	if err != nil {
		return err
	}
	byName := map[string]Template{}
	for _, t := range remote {
		byName[t.Name] = t
	}
	names := opts.Names
	if len(names) == 0 {
		for _, t := range remote {
			names = append(names, t.Name)
		}
	}

	sheets := map[string]string{}
	var errs []error
	for _, name := range names {
		srv, ok := byName[name]
		if !ok {
			errs = append(errs, fmt.Errorf("%s: not on the server", name))
			continue
		}
		e, err := api.exportTemplate(srv.ID)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		if v := e.Active(); v != nil && v.StyleSheet != nil && v.StyleSheet.CSS != "" {
			sheets[v.StyleSheet.Name] = v.StyleSheet.CSS
		}
		tdir := filepath.Join(dir, name)
		if _, err := os.Stat(tdir); err == nil && !opts.Force {
			local, lerrs := loadTemplate(os.DirFS(dir), name)
			if len(lerrs) > 0 {
				fmt.Fprintf(w, "! %-28s skipped: local folder has problems (%v); use --force to overwrite\n", name, errors.Join(lerrs...))
				continue
			}
			if ch := diffTemplate(local, e); ch.Action != ActUnchanged {
				fmt.Fprintf(w, "! %-28s skipped: differs locally; run plan, or use --force to overwrite\n", name)
				continue
			}
			fmt.Fprintf(w, "= %-28s up to date\n", name)
			continue
		}
		if err := writeTemplate(tdir, e); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		fmt.Fprintf(w, "< %s\n", name)
	}

	for _, name := range sortedKeys(sheets) {
		path := filepath.Join(dir, styleSheetsDir, name+".css")
		if cur, err := os.ReadFile(path); err == nil {
			if normText(string(cur)) == normText(sheets[name]) {
				continue
			}
			if !opts.Force {
				fmt.Fprintf(w, "! stylesheet %-17s skipped: differs locally; use --force to overwrite\n", name)
				continue
			}
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(sheets[name]), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(w, "< stylesheet %s\n", name)
	}
	return errors.Join(errs...)
}
