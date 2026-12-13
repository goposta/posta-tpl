// SPDX-License-Identifier: Apache-2.0

package postatpl

import (
	"context"
	"errors"
	"fmt"
	"io"
)

// ErrBlocked is returned by Sync, wrapped, when templates were left alone; see TemplateChange.Reason.
var ErrBlocked = errors.New("templates blocked")

type SyncOptions struct {
	// Names limits the sync to these templates and the stylesheets they use; empty means all.
	Names []string
	// Force updates templates last edited with the visual builder instead of blocking them.
	Force bool
	// Draft creates new versions without activating them.
	Draft bool
	// Output receives one line per change, and nothing when nothing changed; nil discards them.
	Output io.Writer
}

// Sync plans and pushes in one call, so an app can run it on every start.
func (c *Client) Sync(ctx context.Context, proj *Project, opts SyncOptions) (*Plan, error) {
	plan, err := c.Plan(ctx, proj, PlanOptions{Names: opts.Names, Force: opts.Force, Draft: opts.Draft})
	if err != nil {
		return nil, err
	}
	if plan.Changes() > 0 {
		if err := c.Push(ctx, plan, PushOptions{Draft: opts.Draft, Output: opts.Output}); err != nil {
			return plan, err
		}
	}
	if b := plan.Blocked(); b > 0 {
		return plan, fmt.Errorf("%w: %d edited with the visual builder on the server", ErrBlocked, b)
	}
	return plan, nil
}
