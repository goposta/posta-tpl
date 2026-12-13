// SPDX-License-Identifier: Apache-2.0

package postatpl

import (
	"context"
	"errors"
	"fmt"
	"io"
)

const maxSyncAttempts = 5

// ErrConflict means another writer changed the template during the push; planning again resolves it.
var ErrConflict = errors.New("changed on the server during push")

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
	planOpts := PlanOptions{Names: opts.Names, Force: opts.Force, Draft: opts.Draft}
	plan, err := c.Plan(ctx, proj, planOpts)
	if err != nil {
		return nil, err
	}
	// Each conflict means another replica got further, so this converges well before the bound.
	for attempt := 1; plan.Changes() > 0; attempt++ {
		err := c.Push(ctx, plan, PushOptions{Draft: opts.Draft, Output: opts.Output})
		if !errors.Is(err, ErrConflict) || attempt == maxSyncAttempts {
			if err != nil {
				return plan, err
			}
			break
		}
		if plan, err = c.Plan(ctx, proj, planOpts); err != nil {
			return nil, err
		}
	}
	if b := plan.Blocked(); b > 0 {
		return plan, fmt.Errorf("%w: %d edited with the visual builder on the server", ErrBlocked, b)
	}
	return plan, nil
}
