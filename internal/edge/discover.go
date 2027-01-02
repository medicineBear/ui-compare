package edge

import (
	"context"
	"time"

	"ui-compare/internal/capture"
)

// Frame numbers are probe-local indexes, never browser or CDP identifiers.
// The old benchmark expects a root path of [] and a path per child.
type discoveryFrame struct {
	Frame            int      `json:"frame"`
	Parent           *int     `json:"parent,omitempty"`
	Frames           []string `json:"frames"`
	Depth            int      `json:"depth"`
	Status           string   `json:"status"`
	Reason           string   `json:"reason,omitempty"`
	Visible          bool     `json:"visible"`
	ScrollCount      int      `json:"scrollCount"`
	ScrollCandidates int      `json:"scrollCandidates"`
}

// Discovery exposes aggregate counts, never page text or selectors.
type Discovery struct {
	Frames, Regions        [2]int
	Pairs, Pending, Issues int
}

func (c *collection) exportDiscovery(dir string, notify func(Discovery)) error {
	if err := c.saveDiscovery(dir); err != nil {
		return err
	}
	if err := c.config.ExportAutoContext(c.task, dir); err != nil {
		return err
	}
	if notify != nil {
		summary := Discovery{Pairs: len(c.pairs), Pending: len(c.pending), Issues: len(c.config.DiscoveryIssues)}
		for i, in := range c.inventory {
			summary.Frames[i] = in.frames
			summary.Regions[i] = len(in.items)
		}
		notify(summary)
	}
	return nil
}

// Discover never samples pixels or resolves state and mask anchors. As in
// the original CLI, those anchors are checked during actual capture.
func (m *Manager) Discover(ctx context.Context, a Access, cfg *capture.Config, dir string, notify func(Discovery)) error {
	return m.withLive(ctx, a, time.Duration(min(cfg.Timeout, 600))*time.Second, func(r *liveRun) error {
		config, err := r.config(CaptureOptions{Access: a, Config: cfg})
		if err != nil {
			return err
		}
		if err = r.automatic(config.Scope, config.DialogSelectors()); err != nil {
			return err
		}
		c := collection{liveRun: r, config: config}
		if err = c.discover(); err != nil {
			return err
		}
		return c.exportDiscovery(dir, notify)
	})
}
