package edge

import (
	"context"
	"errors"
	"sync"
	"time"
)

type Request struct {
	Pair
	Key       string `json:"key"`
	Port      int    `json:"port"`
	Confirmed bool   `json:"confirmed"`
}

// A single window has a single connection. Serialize CDP operations and
// invalidate the entire selection on connection loss or shutdown.
type Manager struct {
	mu       sync.Mutex
	lifetime context.Context
	stop     context.CancelFunc
	active   *session
	cleanup  func() // additional managed profile or disposable demo directory
	// Cancellation of a launch or probe must not wait for the CDP lock.
	pendingMu sync.Mutex
	pending   context.CancelFunc
}

func New() *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{lifetime: ctx, stop: cancel}
}

func (m *Manager) Shutdown() {
	m.stop()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.disconnect()
}

func (m *Manager) Cancel() {
	m.pendingMu.Lock()
	defer m.pendingMu.Unlock()
	if m.pending != nil {
		m.pending()
	}
}

func disconnect(p *protocol, managed bool) {
	if managed {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := p.call(ctx, "", "Browser.close", nil, nil)
		cancel()
		if err != nil && p.process != nil {
			// If the original wire timed out or was interrupted, retry only on
			// the exact endpoint verified during this launch. Use a fresh
			// bounded context: the old command may have consumed its deadline.
			// Never reread a reused profile's port.
			retryCtx, retryCancel := context.WithTimeout(context.Background(), 2*time.Second)
			if retry, e := connect(retryCtx, p.port, p.path); e == nil {
				_ = retry.call(retryCtx, "", "Browser.close", nil, nil)
				retry.close()
			}
			retryCancel()
		}
	}
	// Closing this socket also detaches its page sessions. Never close
	// windows or navigate pages in a user-supplied debugging instance.
	p.close()
	if managed && p.exited != nil {
		select {
		case <-p.exited:
		case <-time.After(3 * time.Second):
			// Last resort for a hung owned process. Use the retained child
			// handle, never a profile lookup, PID scan, or executable name.
			if p.process != nil {
				_ = p.process.Kill()
				select {
				case <-p.exited:
				case <-time.After(2 * time.Second):
				}
			}
		}
	}
}

func (m *Manager) disconnect() {
	if m.active != nil {
		disconnect(m.active.protocol, m.active.state.Managed)
		m.active = nil
	}
	if m.cleanup != nil {
		m.cleanup()
		m.cleanup = nil
	}
}

func (m *Manager) state() State {
	if m.active == nil {
		return State{Tabs: []Tab{}, Skipped: map[string]int{}}
	}
	return m.active.state
}

func (m *Manager) Do(parent context.Context, action string, req Request) (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lifetime.Err() != nil || parent.Err() != nil {
		return m.state(), errLost
	}
	timeout := 5 * time.Second
	if action == "launch" {
		timeout = 20 * time.Second
	} else if action == "probe" {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	stop := context.AfterFunc(m.lifetime, cancel)
	defer stop()
	if action == "disconnect" {
		m.disconnect()
		return m.state(), nil
	}
	if action == "launch" || action == "connect" {
		if m.active != nil {
			return m.state(), errors.New("已连接，请先断开当前实例")
		}
		m.pendingMu.Lock()
		m.pending = cancel
		m.pendingMu.Unlock()
		err := m.open(ctx, action == "launch", req)
		m.pendingMu.Lock()
		m.pending = nil
		m.pendingMu.Unlock()
		if ctx.Err() == context.Canceled {
			m.disconnect()
			return m.state(), errors.New("已取消连接")
		}
		return m.state(), err
	}
	s := m.active
	if s == nil {
		if action == "status" {
			return m.state(), nil
		}
		return m.state(), errors.New("请先连接专用 Edge")
	}
	// Never interrupt a WebSocket read for a user cancellation. Stop between
	// probe commands so that the bound tabs can be used again immediately.
	var err error
	if action == "probe" {
		task, stopTask := context.WithTimeout(ctx, 25*time.Second)
		m.pendingMu.Lock()
		m.pending = stopTask
		m.pendingMu.Unlock()
		err = s.probe(ctx, task, req)
		m.pendingMu.Lock()
		m.pending = nil
		m.pendingMu.Unlock()
		if task.Err() != nil && err != errLost {
			s.invalidateProbe()
			err = errors.New("已取消探测")
			if task.Err() == context.DeadlineExceeded {
				err = errors.New("页面探测超时，请等待页面稳定后重试")
			}
		}
		stopTask()
	} else {
		err = s.perform(ctx, action, req)
	}
	if err != errLost && s.dirty {
		if s.clear(ctx, errChanged.Error()) == errLost {
			err = errLost
		}
	}
	if err == errLost || ctx.Err() != nil {
		m.disconnect()
		return m.state(), errLost
	}
	return m.state(), err
}

func (m *Manager) open(ctx context.Context, owned bool, req Request) error {
	var p *protocol
	var err error
	if owned {
		p, err = launch(ctx)
	} else {
		if !req.Confirmed {
			return errors.New("请确认这是获准使用、仅监听本机的专用 Edge 实例")
		}
		p, err = connect(ctx, req.Port, "")
	}
	if err != nil {
		return err
	}
	m.active, err = start(ctx, p, owned)
	if err != nil {
		disconnect(p, owned)
	}
	return err
}

func (s *session) perform(ctx context.Context, action string, req Request) error {
	if action == "unbind" {
		return s.clear(ctx, "")
	}
	if err := s.refresh(ctx); err != nil {
		if err != errLost && s.clear(ctx, "无法核对当前页面，绑定已解除") == errLost {
			return errLost
		}
		return err
	}
	switch action {
	case "diagnose":
		return s.diagnose(ctx, req.Pair)
	case "refresh", "status":
		return nil
	case "new":
		return s.newTab(ctx)
	case "focus":
		p, err := s.selected(req.Key)
		if err != nil {
			return err
		}
		return s.activate(ctx, p.targetID)
	case "bind":
		err := s.bind(ctx, req.Pair)
		if err != nil && s.state.Bound == nil && len(s.bound) > 0 {
			if s.clear(ctx, errChanged.Error()) == errLost {
				return errLost
			}
		}
		return err
	default:
		return errors.New("不支持的标签页操作")
	}
}
