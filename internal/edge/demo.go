package edge

import (
	"context"
	"errors"
	"os"
	"time"

	"ui-compare/internal/fixtures"
)

var errDemo = errors.New("演示页面与预期不符，请重新启动本地演示")

// StartDemo creates a disposable, isolated browser. Only this path can perform
// synthetic clicks and confirm frame origins without the desktop operator.
// The caller owns both the returned Manager (Shutdown) and the Site (Close).
func StartDemo(parent context.Context, site *fixtures.Site, headless bool) (*Manager, Access, error) {
	c, valid := site.Options()
	if !valid || !site.Owns(c.Before) || !site.Owns(c.After) {
		return nil, Access{}, errDemo
	}
	if err := parent.Err(); err != nil {
		return nil, Access{}, err
	}
	ctx, cancel := context.WithTimeout(parent, time.Minute)
	defer cancel()
	profile, err := os.MkdirTemp("", "UICompare-demo-*")
	if err != nil {
		return nil, Access{}, errLaunch
	}
	m := New()
	m.cleanup = func() {
		// Windows may retain a file handle briefly after Browser.close.
		for range 10 {
			if os.RemoveAll(profile) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	// The top-level metrics override alone can leave cross-process frames
	// at the display's native scale. Keep the entire disposable browser at
	// the fixture's 1:1 scale so frame masks and screenshots agree.
	p, err := launchProfile(ctx, profile, headless, "--force-device-scale-factor=1")
	if err == nil {
		m.active, err = start(ctx, p, true)
		if err != nil {
			disconnect(p, true)
		}
	}
	var access Access
	if err == nil {
		access, err = m.prepareDemo(ctx, site, c)
	}
	if err != nil || ctx.Err() != nil {
		m.Shutdown()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, Access{}, err
	}
	return m, access, nil
}

func (m *Manager) prepareDemo(ctx context.Context, site *fixtures.Site, c fixtures.Options) (Access, error) {
	s := m.active
	var ids [2]string
	urls := [2]string{c.Before, c.After}
	for i, url := range urls {
		if !site.Owns(url) {
			return Access{}, errDemo
		}
		var target struct{ TargetID string }
		if err := s.call(ctx, "", "Target.createTarget", map[string]string{"url": url}, &target); err != nil {
			return Access{}, err
		}
		if target.TargetID == "" {
			return Access{}, errDemo
		}
		ids[i] = target.TargetID
		var attach struct{ SessionID string }
		if err := s.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": ids[i], "flatten": true}, &attach); err != nil {
			return Access{}, err
		}
		sid := attach.SessionID
		if sid == "" {
			return Access{}, errDemo
		}
		if c.Login {
			if err := s.waitDemo(ctx, site, sid, url+"login", "[data-demo-login]"); err != nil {
				return Access{}, err
			}
			if i == 0 {
				// The old side lands on a synthetic home page. Reopen only
				// the site's original target in this same disposable tab.
				if err := s.waitDemo(ctx, site, sid, url+"home", ""); err != nil {
					return Access{}, err
				}
				if !site.Owns(c.Before) {
					return Access{}, errDemo
				}
				var navigation struct{ ErrorText string }
				if err := s.call(ctx, sid, "Page.navigate", map[string]string{"url": c.Before}, &navigation); err != nil {
					return Access{}, err
				}
				if navigation.ErrorText != "" {
					return Access{}, errDemo
				}
			}
		}
		if err := s.waitDemo(ctx, site, sid, url, ""); err != nil {
			return Access{}, err
		}
		if err := s.call(ctx, "", "Target.detachFromTarget", map[string]string{"sessionId": sid}, nil); err != nil {
			return Access{}, err
		}
	}
	// Bind by the two IDs that we created, even when the page titles match.
	if err := s.refresh(ctx); err != nil {
		return Access{}, err
	}
	for i, id := range ids {
		if s.pages[id].address != urls[i] {
			return Access{}, errDemo
		}
	}
	pair := Pair{Before: s.pages[ids[0]].tab.Key, After: s.pages[ids[1]].tab.Key}
	if err := s.bind(ctx, pair); err != nil {
		return Access{}, err
	}
	for i, d := range s.bound {
		metrics := map[string]any{"width": 1440, "height": 1000, "deviceScaleFactor": 1, "mobile": false}
		if err := s.call(ctx, d.sessionID, "Emulation.setDeviceMetricsOverride", metrics, nil); err != nil {
			return Access{}, err
		}
		if c.Dialog {
			if err := s.waitDemo(ctx, site, d.sessionID, urls[i], "[data-demo-open]"); err != nil {
				return Access{}, err
			}
		}
	}
	return m.reviewDemo(ctx, site, c, pair)
}

// Both the committed document and its isolated world must still have the exact
// expected URL. The selector and URL are passed as data, never as JavaScript.
func (s *session) waitDemo(ctx context.Context, site *fixtures.Site, sid, expected, selector string) error {
	const action = `function(url, selector){
		if (location.href !== url || document.readyState !== "complete") return false;
		if (!selector) return true;
		const controls = document.querySelectorAll(selector);
		if (controls.length !== 1 || !controls[0].getClientRects().length) return false;
		controls[0].click();
		return selector !== "[data-demo-open]" || !!document.querySelector('dialog[aria-label="订单详情"][open]');
	}`
	for range 200 {
		if _, ok := site.Options(); !ok {
			return errDemo
		}
		tree, err := s.tree(ctx, sid)
		if err != nil {
			return err
		}
		f := tree.Frame
		if f.UnreachableURL != "" || f.ParentID != "" {
			return errDemo
		}
		if f.URL+f.URLFragment == expected && f.LoaderID != "" {
			host, _ := origin(expected)
			if source, _ := origin(f.SecurityOrigin); source != host {
				return errDemo
			}
			world, err := s.isolated(ctx, sid, f)
			if err != nil {
				return err
			}
			var ok bool
			err = s.jsValue(ctx, sid, "Runtime.callFunctionOn", map[string]any{
				"functionDeclaration": action, "executionContextId": world,
				"arguments": []map[string]string{{"value": expected}, {"value": selector}},
			}, &ok)
			if err != nil || ok {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return errDemo
}

func (m *Manager) reviewDemo(ctx context.Context, site *fixtures.Site, c fixtures.Options, pair Pair) (Access, error) {
	req := Request{Pair: pair}
	for range 8 {
		state, err := m.Do(ctx, "probe", req)
		if err != nil {
			return Access{}, err
		}
		report := state.Probe
		if report == nil || report.Blocked != "" || !site.Owns(c.Before) || !site.Owns(c.After) {
			return Access{}, errDemo
		}
		// Only the exact embedded routes served by this Site can receive
		// extra grants. Reject other ports, opaque origins and new paths.
		for f := range m.active.grants {
			source, _ := origin(f.SecurityOrigin)
			if source != c.Embedded || f.URLFragment != "" || !site.Owns(f.URL) {
				return Access{}, errDemo
			}
		}
		if report.Review != "" {
			d := report.Before.Display
			if d == nil || d.Width != 1440 || d.Height != 1000 || d.DPR != 1 {
				return Access{}, errDisplay
			}
			return Access{Pair: pair, Review: report.Review, Confirmed: true}, nil
		}
		if report.Token == "" || len(m.active.grants) == 0 {
			return Access{}, errDemo
		}
		req.Key, req.Confirmed = report.Token, true
	}
	return Access{}, errDemo
}
