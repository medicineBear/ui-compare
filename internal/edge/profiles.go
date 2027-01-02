package edge

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

// Only the CLI's managed login flow uses two sockets. Each browser keeps
// its own cookies and storage. Never extend an external connection's scope.
type profilePair struct {
	after    *session
	owners   map[string]*protocol
	original [2]string
}

func (s *session) targets(ctx context.Context) ([]target, error) {
	var reply struct{ TargetInfos []target }
	if err := s.call(ctx, "", "Target.getTargets", nil, &reply); err != nil {
		return nil, err
	}
	if s.profiles == nil {
		return reply.TargetInfos, nil
	}
	owners := make(map[string]*protocol)
	var targets []target
	for _, browser := range []*session{s, s.profiles.after} {
		if browser != s {
			reply.TargetInfos = nil
			if err := browser.call(ctx, "", "Target.getTargets", nil, &reply); err != nil {
				return nil, err
			}
		}
		for _, t := range reply.TargetInfos {
			if t.BrowserContextID != browser.scope || t.TargetID == "" {
				continue
			}
			if owners[t.TargetID] != nil {
				return nil, errChanged
			}
			owners[t.TargetID] = browser.protocol
			// list sees only default-context targets that passed the check above.
			t.BrowserContextID = s.scope
			targets = append(targets, t)
		}
	}
	s.profiles.owners = owners
	return targets, nil
}

func (s *session) ownerProtocol(id string) *protocol {
	if s.profiles != nil {
		return s.profiles.owners[id]
	}
	return s.protocol
}

func (s *session) attachTarget(ctx context.Context, id string) (string, error) {
	p := s.ownerProtocol(id)
	if p == nil {
		return "", errChanged
	}
	var a struct{ SessionID string }
	if err := p.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": id, "flatten": true}, &a); err != nil {
		return "", err
	}
	if a.SessionID == "" || s.sessions[a.SessionID] != nil {
		return "", errCommand
	}
	if s.sessions != nil {
		s.sessions[a.SessionID] = p
	}
	return a.SessionID, nil
}

func (s *session) detachTarget(ctx context.Context, sid string) error {
	p := s.protocol
	if s.sessions != nil {
		p = s.sessions[sid]
		if p == nil {
			return errChanged
		}
		delete(s.sessions, sid)
	}
	return p.call(ctx, "", "Target.detachFromTarget", map[string]string{"sessionId": sid}, nil)
}

func launchPair(parent context.Context, headless bool) (*Manager, error) {
	root, err := filepath.Abs(".profiles")
	if err != nil || os.MkdirAll(root, 0700) != nil {
		return nil, errLaunch
	}
	if st, err := os.Lstat(root); err != nil || !st.IsDir() {
		return nil, errLaunch
	}
	m := New()
	for i, side := range sides {
		ctx, cancel := context.WithTimeout(parent, 20*time.Second)
		// OOPIFs inherit process scale, not the top tab's metrics override.
		// Apply the same CSS-pixel scale only to these two owned processes.
		p, err := launchProfile(ctx, filepath.Join(root, side), headless, "--force-device-scale-factor=1")
		var browser *session
		if err == nil {
			browser, err = start(ctx, p, true)
			if err != nil {
				disconnect(p, true)
			}
		}
		cancel()
		if err != nil {
			m.Shutdown()
			return nil, err
		}
		if i == 0 {
			m.active = browser
			continue
		}
		m.cleanup = func() { disconnect(p, true) }
		s := m.active
		s.profiles = &profilePair{after: browser}
		s.sessions = map[string]*protocol{}
		s.scopes[browser.scope] = true
		p.onEvent = s.observe
	}
	return m, nil
}

// Retry only in the original managed tab to retain sessionStorage after
// SSO. If it was closed, create a fresh tab in that side's own profile.
func (s *session) openEntry(ctx context.Context, i int, url string) error {
	if s.profiles == nil || !s.state.Managed {
		return errChanged
	}
	p := s.protocol
	if i == 1 {
		p = s.profiles.after.protocol
	}
	id := s.profiles.original[i]
	if id == "" || s.ownerProtocol(id) != p {
		var created struct{ TargetID string }
		if err := p.call(ctx, "", "Target.createTarget", map[string]string{"url": url}, &created); err != nil {
			return err
		}
		if created.TargetID == "" {
			return errCommand
		}
		s.profiles.original[i] = created.TargetID
		return nil
	}
	sid, err := s.attachTarget(ctx, id)
	if err != nil {
		return err
	}
	defer s.detachTarget(ctx, sid)
	return s.call(ctx, sid, "Page.navigate", map[string]string{"url": url}, nil)
}
