package edge

import (
	"context"
	"encoding/json"
	"errors"
)

type session struct {
	*protocol
	profiles  *profilePair
	scope     string
	scopes    map[string]bool
	state     State
	sequence  int
	pages     map[string]page
	bound     []document
	dirty     bool
	remote    map[string][]string
	inspected map[string]bool
	grants    map[frame]bool
	reviewed  map[frame]string
	selection *Preview
	revision  uint64
	monitor   tabMonitor
}

type document struct {
	page
	sessionID string
	frameID   string
	loaderID  string
}

func start(ctx context.Context, p *protocol, managed bool) (*session, error) {
	var scopes struct{ DefaultBrowserContextID string }
	if err := p.call(ctx, "", "Target.getBrowserContexts", nil, &scopes); err != nil || scopes.DefaultBrowserContextID == "" {
		return nil, errors.New("无法确认 Edge 默认窗口范围，请检查浏览器版本和策略")
	}
	s := &session{
		protocol: p,
		scope:    scopes.DefaultBrowserContextID,
		scopes:   map[string]bool{scopes.DefaultBrowserContextID: true},
		state:    State{Connected: true, Managed: managed},
	}
	p.onEvent = s.observe
	// Target discovery feeds the tab diagnostics (opened/closed/backfill).
	// It is advisory: a browser that rejects it still enumerates on refresh.
	_ = p.call(ctx, "", "Target.setDiscoverTargets", map[string]bool{"discover": true}, nil)
	if err := s.refresh(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// Only monitor the two documents the operator explicitly bound. A subframe
// changing is not a top-level navigation. A same-URL reload is.
func (s *session) observe(sessionID, method string, params json.RawMessage) {
	// Target lifecycle feeds the tab diagnostics before any binding exists.
	switch method {
	case "Target.targetCreated":
		var v struct{ TargetInfo target }
		if json.Unmarshal(params, &v) == nil && v.TargetInfo.Type == "page" && v.TargetInfo.Subtype == "" &&
			v.TargetInfo.BrowserContextID != "" && s.scopes[v.TargetInfo.BrowserContextID] && v.TargetInfo.TargetID != "" {
			s.monitor.created(v.TargetInfo.TargetID)
		}
	case "Target.targetDestroyed":
		var v struct{ TargetID string }
		if json.Unmarshal(params, &v) == nil && v.TargetID != "" {
			s.monitor.destroyed(v.TargetID)
		}
	}
	if len(s.bound) == 0 {
		return
	}
	if method == "Target.detachedFromTarget" {
		var detached struct{ SessionID string }
		if json.Unmarshal(params, &detached) != nil {
			s.dirty = true
			return
		}
		sessionID = detached.SessionID
	}
	for _, d := range s.bound {
		if sessionID != d.sessionID {
			continue
		}
		switch method {
		case "Page.frameAttached", "Page.frameDetached", "Page.frameNavigated", "Page.navigatedWithinDocument", "Page.frameStartedLoading":
			s.invalidateProbe()
		}
		switch method {
		case "Inspector.targetCrashed", "Inspector.detached", "Target.detachedFromTarget":
			s.dirty = true
		case "Page.frameNavigated":
			var v struct{ Frame struct{ ParentID string } }
			if json.Unmarshal(params, &v) != nil || v.Frame.ParentID == "" {
				s.dirty = true
			}
		case "Page.navigatedWithinDocument", "Page.frameDetached", "Page.frameStartedLoading":
			var v struct{ FrameID string }
			if json.Unmarshal(params, &v) != nil || v.FrameID == d.frameID {
				s.dirty = true
			}
		}
	}
}

func (s *session) document(ctx context.Context, d *document) error {
	tree, err := s.tree(ctx, d.sessionID)
	if err != nil {
		return err
	}
	f := tree.Frame
	if f.ID == "" || f.LoaderID == "" || f.UnreachableURL != "" || f.URL+f.URLFragment != d.address {
		return errChanged
	}
	if d.frameID != "" && (d.frameID != f.ID || d.loaderID != f.LoaderID) {
		return errChanged
	}
	d.frameID, d.loaderID = f.ID, f.LoaderID
	return nil
}

func (s *session) clear(ctx context.Context, notice string) error {
	s.invalidateProbe()
	s.selection = nil // detaching the two page sessions releases their objects
	old := s.bound
	s.bound = nil
	s.dirty = false
	s.state.Bound = nil
	s.state.Notice = notice
	for _, d := range old {
		err := s.detachTarget(ctx, d.sessionID)
		if err == errLost {
			return err
		}
	}
	return nil
}

func (s *session) refresh(ctx context.Context) error {
	if v := s.selection; v != nil && (s.state.Probe == nil || s.state.Probe.Review != v.Review) {
		s.selection = nil
		if err := s.releaseSelection(ctx, v.group); err != nil {
			return err
		}
	}
	targets, err := s.targets(ctx)
	if err != nil {
		return err
	}
	s.list(targets)
	for i := range s.bound {
		d := &s.bound[i]
		if s.dirty || s.pages[d.targetID].tab.Key != d.tab.Key {
			return s.clear(ctx, errChanged.Error())
		}
		if err := s.document(ctx, d); err != nil {
			if err == errLost {
				return err
			}
			return s.clear(ctx, errChanged.Error())
		}
	}
	if s.dirty {
		return s.clear(ctx, errChanged.Error())
	}
	return nil
}

func (s *session) bind(ctx context.Context, pair Pair) error {
	if pair.Before == "" || pair.After == "" || pair.Before == pair.After {
		return errors.New("请选择两个不同的标签页")
	}
	if s.state.Bound != nil {
		return errors.New("请先解除当前绑定")
	}
	before, err := s.selected(pair.Before)
	if err != nil {
		return err
	}
	after, err := s.selected(pair.After)
	if err != nil {
		return err
	}
	for _, p := range []page{before, after} {
		sid, err := s.attachTarget(ctx, p.targetID)
		if err != nil {
			return err
		}
		s.bound = append(s.bound, document{page: p, sessionID: sid})
		if err := s.call(ctx, sid, "Page.enable", nil, nil); err != nil {
			return err
		}
		if err := s.document(ctx, &s.bound[len(s.bound)-1]); err != nil {
			return err
		}
	}
	// Recheck both targets after attaching the second one. Never substitute
	// a matching address when the original page disappears during binding.
	if err := s.refresh(ctx); err != nil {
		return err
	}
	if len(s.bound) != 2 {
		return errChanged
	}
	s.state.Bound = &pair
	s.state.Notice = ""
	return nil
}

func (s *session) activate(ctx context.Context, id string) error {
	p := s.ownerProtocol(id)
	if p == nil {
		return errChanged
	}
	return p.call(ctx, "", "Target.activateTarget", map[string]string{"targetId": id}, nil)
}

func (s *session) newTab(ctx context.Context) error {
	var result struct{ TargetID string }
	if err := s.call(ctx, "", "Target.createTarget", map[string]string{"url": "about:blank"}, &result); err != nil {
		return err
	}
	if result.TargetID == "" {
		return errCommand
	}
	if err := s.activate(ctx, result.TargetID); err != nil {
		return err
	}
	return s.refresh(ctx)
}
