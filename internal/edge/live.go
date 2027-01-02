package edge

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"time"

	"ui-compare/internal/capture"
	"ui-compare/internal/comparison"
)

var (
	errReview  = errors.New("请重新探测并核对当前页面和全部框架来源")
	errDisplay = errors.New("显示环境不一致，请将两页置于同一窗口、重置缩放后再探测")
)

func (p *Probe) ready() error {
	for _, side := range []*PageInfo{&p.Before, &p.After} {
		if len(side.Frames) == 0 || side.Display == nil {
			return errReview
		}
		for _, f := range side.Frames {
			switch f.Status {
			case "hidden", "empty":
			case "ok":
				if f.Password {
					return errors.New("检测到可见密码框，请完成登录后重新探测")
				}
			default:
				return errors.New("有框架尚未就绪或未经确认，请检查框架列表后重新探测")
			}
		}
	}
	d := *p.Before.Display
	if d != *p.After.Display || d.Width <= 0 || d.Height <= 0 || d.Width > 12_000_000/d.Height || d.Scale != 1 || d.DPR <= 0 {
		return errDisplay
	}
	return nil
}

// display reads the committed main document's viewport, DPR, zoom, language and
// theme in its read-only isolated world, without relying on the last scan.
func (s *session) display(ctx context.Context, d *document) (Display, error) {
	tree, err := s.tree(ctx, d.sessionID)
	if err != nil {
		return Display{}, err
	}
	f := tree.Frame
	if f.ID == "" || f.LoaderID == "" || f.UnreachableURL != "" || f.URL+f.URLFragment != d.address {
		return Display{}, errChanged
	}
	if d.frameID != "" && (d.frameID != f.ID || d.loaderID != f.LoaderID) {
		return Display{}, errChanged
	}
	world, err := s.isolated(ctx, d.sessionID, f)
	if err != nil {
		return Display{}, err
	}
	var env Display
	if err := s.evaluate(ctx, d.sessionID, world, displayJS, &env); err != nil {
		return Display{}, err
	}
	return env, nil
}

func waitDisplay(ctx context.Context, delay time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(delay):
		return nil
	}
}

// recheckDisplay mirrors the legacy preflight bring-to-front retry. A
// between-sides display mismatch may be a background tab retaining its old
// viewport; focus each bound page once, wait briefly, and re-measure. If the
// values recover, the probe carries the corrected displays; otherwise the
// original errDisplay is returned unchanged.
func (s *session) recheckDisplay(ctx, task context.Context, p *Probe) error {
	err := p.ready()
	if err == nil || err != errDisplay {
		return err
	}
	before, after := p.Before.Display, p.After.Display
	if before == nil || after == nil || *before == *after {
		return errDisplay
	}
	for i := range s.bound {
		if err := s.activate(ctx, s.bound[i].targetID); err != nil {
			return err
		}
		if err := waitDisplay(task, 180*time.Millisecond); err != nil {
			return err
		}
		env, err := s.display(ctx, &s.bound[i])
		if err != nil {
			return err
		}
		if i == 0 {
			p.Before.Display = &env
		} else {
			p.After.Display = &env
		}
	}
	return p.ready()
}

func (r *scan) identities() map[frame]string {
	keys := make(map[frame]string, len(r.frames))
	for _, f := range r.frames {
		keys[f.frame] = f.status
	}
	return keys
}

// Access is valid only for the exact pair and document set reviewed in the
// desktop. Raw CDP targets, URLs and execution contexts never enter this API.
type Access struct {
	Pair
	Review    string `json:"review"`
	Confirmed bool   `json:"confirmed"`
}

type liveRun struct {
	*scan
	group string
	env   Display
	pages [2]*livePage
}

type livePage struct {
	doc           *liveDoc
	tab           document
	frames        []*liveDoc
	skipped       []comparison.SkippedFrame
	scope         dialogScope
	state         *element
	stateSelector string
	baseline      string
}

type liveDoc struct {
	inspectedFrame
	run            *liveRun
	parent         *liveDoc
	owner          objectID
	required       []string
	ownerSelectors map[string]error
}

// A typed reference keeps arguments as data, even when a selector, label or
// user-specified rule contains quotes or delimiter-like strings.
type objectID string

func (d *liveDoc) params(fn string, on objectID, args ...any) map[string]any {
	params := map[string]any{"functionDeclaration": fn, "silent": true, "objectGroup": d.run.group}
	if on != "" {
		params["objectId"] = on
	} else {
		params["executionContextId"] = d.world
	}
	values := make([]map[string]any, 0, len(args))
	for _, arg := range args {
		if id, ok := arg.(objectID); ok && id != "" {
			values = append(values, map[string]any{"objectId": id})
		} else {
			values = append(values, map[string]any{"value": arg})
		}
	}
	params["arguments"] = values
	return params
}

func (d *liveDoc) value(on objectID, fn string, out any, args ...any) error {
	if out == nil {
		out = new(any)
	}
	return d.run.jsValue(d.run.ctx, d.sid, "Runtime.callFunctionOn", d.params(fn, on, args...), out)
}

func (d *liveDoc) ref(on objectID, fn string, args ...any) (objectID, error) {
	params := d.params(fn, on, args...)
	return d.object(params)
}

func (d *liveDoc) object(params map[string]any) (objectID, error) {
	var reply struct {
		Result           struct{ ObjectID objectID }
		ExceptionDetails json.RawMessage
	}
	if err := d.run.call(d.run.ctx, d.sid, "Runtime.callFunctionOn", params, &reply); err != nil {
		return "", err
	}
	if reply.ExceptionDetails != nil || reply.Result.ObjectID == "" {
		return "", errCommand
	}
	return reply.Result.ObjectID, nil
}

func (d *liveDoc) eval(script string, out any) error {
	return d.run.evaluate(d.run.ctx, d.sid, d.world, script, out)
}

func (r *liveRun) close(err error) error {
	for sid := range r.checked {
		if err == errLost {
			break
		}
		if e := r.call(r.ctx, sid, "Runtime.releaseObjectGroup", map[string]string{"objectGroup": r.group}, nil); e == errLost {
			err = e
		}
	}
	return r.detach(err)
}

func (s *session) live(ctx, task context.Context, access Access, fn func(*liveRun) error) (err error) {
	if err = s.perform(ctx, "refresh", Request{}); err != nil {
		return err
	}
	s.state.Diagnosis = nil
	report := s.state.Probe
	if !access.Confirmed || s.state.Bound == nil || access.Pair != *s.state.Bound || report == nil || access.Review == "" || report.Review != access.Review || len(s.reviewed) == 0 {
		return errReview
	}
	r := &liveRun{scan: s.beginScan(ctx, task, s.grants), group: rand.Text()}
	defer func() { err = r.close(err) }()
	current := &Probe{}
	if err = r.inspect(current); err != nil {
		return err
	}
	if err = s.recheckDisplay(ctx, task, current); err != nil {
		return err
	}
	if !maps.Equal(s.reviewed, r.identities()) {
		return errFrameChange
	}
	r.env = *current.Before.Display
	if r.env != *report.Before.Display {
		return errDisplay
	}
	for i, d := range s.bound {
		r.pages[i] = &livePage{tab: d}
	}
	byID := map[string]*liveDoc{}
	for _, item := range r.frames {
		doc := &liveDoc{inspectedFrame: item, run: r}
		page := r.pages[item.side]
		if item.ParentID == "" {
			page.doc = doc
		} else {
			doc.parent = byID[item.ParentID]
			if doc.parent == nil {
				return errFrameChange
			}
			id, e := s.ownerObject(ctx, doc.parent.sid, doc.parent.world, item.ID, r.group)
			if e != nil {
				return e
			}
			doc.owner = objectID(id)
		}
		if item.status != "ok" {
			reason := "隐藏或零尺寸"
			if item.status == "empty" {
				reason = "无 src 的空白文档"
			}
			page.skipped = append(page.skipped, comparison.SkippedFrame{Index: item.index, Reason: reason})
		}
		byID[item.ID] = doc
		page.frames = append(page.frames, doc)
	}
	if err = r.guard(); err != nil {
		return err
	}
	return fn(r)
}

// All sessions, including cross-process children and ignored frame owners,
// are checked again around each sample. A hidden frame becoming visible
// requires another review, even if it comes from a known website.
func (r *liveRun) guard() error {
	if err := r.check(); err != nil {
		return err
	}
	if err := r.perform(r.ctx, "refresh", Request{}); err != nil {
		return err
	}
	if err := r.check(); err != nil {
		return err
	}
	if err := r.verifyFrames(); err != nil {
		return err
	}
	for _, page := range r.pages {
		if err := page.verifyScope(); err != nil {
			return err
		}
		for _, doc := range page.frames {
			if doc.parent != nil {
				if err := doc.checkOwnerSelectors(); err != nil {
					return err
				}
				var owner host
				if err := doc.parent.value(doc.owner, capture.Owner, &owner); err != nil {
					return err
				}
				if owner.Hidden != (doc.status == "hidden") {
					return errFrameChange
				}
				if doc.status == "empty" {
					var empty bool
					if err := doc.eval(capture.Empty, &empty); err != nil {
						return err
					}
					if !empty || owner.Srcdoc || owner.HasSrc {
						return errFrameChange
					}
				}
			} else {
				var env Display
				if err := doc.eval(displayJS, &env); err != nil {
					return err
				}
				if env != r.env {
					return errDisplay
				}
			}
		}
	}
	return r.check()
}

const displayJS = `({width:innerWidth,height:innerHeight,dpr:devicePixelRatio,
 scale:visualViewport?.scale||1,language:navigator.language,
 dark:matchMedia('(prefers-color-scheme: dark)').matches})`

func (r *liveRun) wait(delay time.Duration) error {
	select {
	case <-r.task.Done():
		return r.task.Err()
	case <-time.After(delay):
		return r.check()
	}
}

// Cancellation is cooperative at CDP boundaries. The separate wire context
// remains usable to restore scroll positions, styles and selected targets.
func (m *Manager) withLive(parent context.Context, access Access, timeout time.Duration, fn func(*liveRun) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.active
	if s == nil || m.lifetime.Err() != nil {
		return errLost
	}
	task, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	stop := context.AfterFunc(m.lifetime, cancel)
	defer stop()
	wire, release := context.WithTimeout(context.Background(), timeout+15*time.Second)
	defer release()
	err := s.live(wire, task, access, fn)
	if err == errLost || wire.Err() != nil {
		m.disconnect()
		return errLost
	}
	if s.dirty {
		if s.clear(wire, errChanged.Error()) == errLost {
			m.disconnect()
			return errLost
		}
		return errChanged
	}
	if errors.Is(err, errFrameChange) || errors.Is(err, errDisplay) {
		s.invalidateProbe()
	}
	if task.Err() == context.DeadlineExceeded {
		return errors.New("任务已超时，请检查页面稳定性或缩小对比范围")
	}
	if task.Err() != nil {
		return task.Err()
	}
	return err
}
