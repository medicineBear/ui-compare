package edge

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"time"

	"ui-compare/internal/capture"
)

type Region struct {
	Kind     string `json:"kind"`
	Axes     string `json:"axes"`
	Visible  bool   `json:"visible"`
	Viewport [2]int `json:"viewport"`
	Extent   [2]int `json:"extent"`
	Insets   [4]int `json:"insets"`
	Virtual  bool   `json:"virtual"`
}

type Display struct {
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	DPR      float64 `json:"dpr"`
	Scale    float64 `json:"scale"`
	Language string  `json:"language"`
	Dark     bool    `json:"dark"`
}

type PageInfo struct {
	Display     *Display    `json:"display,omitempty"`
	Frames      []FrameInfo `json:"frames"`
	regionCount int
}

type Probe struct {
	Before  PageInfo `json:"before"`
	After   PageInfo `json:"after"`
	Token   string   `json:"token,omitempty"`
	At      int64    `json:"at"`
	Review  string   `json:"review,omitempty"`
	Blocked string   `json:"blocked,omitempty"`
}

func (s *session) invalidateProbe() {
	s.revision++
	s.state.Diagnosis = nil
	s.inspected = nil
	s.grants = nil
	s.reviewed = nil
	if s.state.Probe != nil {
		s.state.Probe = nil
		s.state.Notice = "框架已变化，请重新探测"
	}
}

// A scan retains only private document identities until the final check.
// Child targets from other tabs cannot be reached through this traversal.
type scan struct {
	*session
	ctx           context.Context
	task          context.Context
	revision      uint64
	approved      map[frame]bool
	extra         map[frame]bool
	pending       bool
	attached      []string
	checked       map[string][]frame
	initialRemote map[string][]string
	visited       map[string]bool
	frames        []inspectedFrame
	side          int
}

type inspectedFrame struct {
	frame
	sid                string
	world, side, index int
	status             string
}

func (s *session) beginScan(ctx, task context.Context, approved map[frame]bool) *scan {
	return &scan{
		session: s, ctx: ctx, task: task, revision: s.revision,
		approved: approved, extra: make(map[frame]bool),
		checked: make(map[string][]frame), visited: make(map[string]bool),
		initialRemote: s.remote,
	}
}

func (r *scan) detach(err error) error {
	for _, sid := range r.attached {
		if err == errLost {
			break
		}
		if e := r.call(r.ctx, "", "Target.detachFromTarget", map[string]string{"sessionId": sid}, nil); e == errLost {
			err = e
		}
	}
	r.attached = nil
	return err
}

func (s *session) probe(ctx, task context.Context, req Request) error {
	if err := s.perform(ctx, "refresh", Request{}); err != nil {
		return err
	}
	if s.state.Bound == nil || *s.state.Bound != req.Pair || len(s.bound) != 2 {
		return errors.New("请先核对并绑定旧版和新版标签页")
	}
	var approved map[frame]bool
	if req.Key != "" || req.Confirmed {
		if req.Key == "" || !req.Confirmed || s.state.Probe == nil || s.state.Probe.Token != req.Key {
			return errors.New("来源确认已失效，请重新探测")
		}
		approved = s.grants
	}
	s.invalidateProbe()
	s.state.Notice = ""
	run := s.beginScan(ctx, task, approved)
	result := &Probe{}
	err := run.detach(run.inspect(result))
	if err != nil {
		return err
	}
	if err = s.perform(ctx, "refresh", Request{}); err != nil {
		return err
	}
	for id := range run.visited {
		if !slices.Equal(run.initialRemote[id], s.remote[id]) {
			return errFrameChange
		}
	}
	if err = run.check(); err != nil {
		return err
	}
	s.grants = run.extra
	if run.pending {
		result.Token = rand.Text()
	} else if err := result.ready(); err != nil {
		result.Blocked = err.Error()
	} else {
		result.Review = rand.Text()
		s.reviewed = run.identities()
	}
	result.At = time.Now().UnixMilli()
	s.inspected = run.visited
	s.state.Probe = result
	return nil
}

func (r *scan) check() error {
	if r.task.Err() != nil {
		return r.task.Err()
	}
	if r.dirty || r.revision != r.session.revision {
		return errFrameChange
	}
	return nil
}

func (r *scan) inspect(result *Probe) error {
	for i, side := range []*PageInfo{&result.Before, &result.After} {
		r.side = i
		d := r.bound[i]
		root, err := r.tree(r.ctx, d.sessionID)
		if err != nil {
			return err
		}
		f := root.Frame
		if f.ID != d.frameID || f.LoaderID != d.loaderID || f.URL+f.URLFragment != d.address || f.ParentID != "" {
			return errFrameChange
		}
		if err = r.walk(side, d.sessionID, root, host{}, 0, d.tab.Origin, ""); err != nil {
			return err
		}
	}
	return r.verifyFrames()
}

func (r *scan) verifyFrames() error {
	// Check even the first page after the second has finished. OOPIF
	// navigations may not have dispatched events on the parent session.
	known := make(map[string]bool, len(r.frames))
	for _, item := range r.frames {
		known[item.ID] = true
	}
	for sid, frames := range r.checked {
		tree, err := r.tree(r.ctx, sid)
		if err != nil {
			return err
		}
		for _, f := range frames {
			node := tree.find(f.ID)
			if node == nil || node.Frame != f {
				return errFrameChange
			}
			// An independent renderer may add a same-process child without a
			// Page.frameAttached event on the top-level session.
			if r.reviewed[f] == "ok" && !r.pending {
				for _, child := range node.ChildFrames {
					if !known[child.Frame.ID] {
						return errFrameChange
					}
				}
			}
		}
	}
	return r.check()
}

func (r *scan) attach(id, parent string) (string, frameTree, error) {
	var a struct{ SessionID string }
	err := r.call(r.ctx, "", "Target.attachToTarget", map[string]any{"targetId": id, "flatten": true}, &a)
	if err != nil {
		return "", frameTree{}, err
	}
	if a.SessionID == "" {
		return "", frameTree{}, errCommand
	}
	r.attached = append(r.attached, a.SessionID)
	tree, err := r.tree(r.ctx, a.SessionID)
	if err == nil && (tree.Frame.ID != id || tree.Frame.ParentID != parent) {
		err = errFrameChange
	}
	return a.SessionID, tree, err
}

type summary struct {
	Ready, Password, Truncated bool
	Hosts                      int
	Display                    Display
	Regions                    []Region
}

func (r *scan) walk(side *PageInfo, sid string, node frameTree, h host, depth int, main, parent string) error {
	if err := r.check(); err != nil {
		return err
	}
	f := node.Frame
	if f.ID == "" || r.visited[f.ID] {
		return errFrameChange
	}
	r.visited[f.ID] = true
	if depth > 32 {
		return errors.New("框架数量或层级超出探测上限，请精简页面后重试")
	}
	// If CDP has not committed a document yet, wait briefly for an update.
	if f.URL == "" || f.LoaderID == "" {
		select {
		case <-r.task.Done():
			return r.task.Err()
		case <-time.After(150 * time.Millisecond):
		}
		tree, err := r.tree(r.ctx, sid)
		if err != nil {
			return err
		}
		current := tree.find(f.ID)
		if current == nil || current.Frame.ParentID != f.ParentID {
			return errFrameChange
		}
		node = *current
		f = node.Frame
	}
	r.checked[sid] = append(r.checked[sid], f)
	row := classify(f, h, main, parent)
	row.Depth = depth
	if row.Status == "approval" {
		r.extra[f] = true
		if r.approved[f] {
			row.Status = ""
			row.Reason = ""
		} else {
			r.pending = true
		}
	}
	if row.Status != "" {
		side.Frames = append(side.Frames, row)
		return nil
	}
	if err := r.check(); err != nil {
		return err
	}
	world, err := r.isolated(r.ctx, sid, f)
	item := inspectedFrame{frame: f, sid: sid, world: world, side: r.side, index: len(side.Frames)}
	var data summary
	if err == nil && depth > 0 && f.URL == "about:blank" && !h.HasSrc && !h.Srcdoc {
		var empty bool
		err = r.evaluate(r.ctx, sid, world, capture.Empty, &empty)
		if err == nil && empty {
			row.Status = "empty"
			row.Reason = "无 src 的空白文档"
			item.status = row.Status
			r.frames = append(r.frames, item)
			side.Frames = append(side.Frames, row)
			return nil
		}
	}
	if err == nil {
		if err = r.check(); err != nil {
			return err
		}
		err = r.evaluate(r.ctx, sid, world, capture.Summary, &data)
	}
	if err != nil {
		if err != errCommand {
			return err
		}
		row.Status = "unavailable"
		row.Reason = "无法读取文档，请检查页面或浏览器策略"
		side.Frames = append(side.Frames, row)
		return nil
	}
	if depth == 0 {
		side.Display = &data.Display
	}
	row.Status = "ok"
	if !data.Ready {
		row.Status = "loading"
		row.Reason = "文档仍在加载，请稍后重新探测"
	}
	if n := 1000 - side.regionCount; len(data.Regions) > n {
		data.Truncated = true
		data.Regions = data.Regions[:n]
	}
	side.regionCount += len(data.Regions)
	row.Regions = data.Regions
	row.Password = data.Password
	row.Truncated = data.Truncated
	item.status = row.Status
	r.frames = append(r.frames, item)
	side.Frames = append(side.Frames, row)
	return r.children(side, sid, node, world, data.Hosts, main, row)
}

// Local children belong to the parent's session. Cross-process children
// appear as separate iframe targets and require a temporary session.
func (r *scan) children(side *PageInfo, sid string, node frameTree, world, hosts int, main string, row FrameInfo) error {
	f := node.Frame
	depth := row.Depth + 1
	children := node.ChildFrames
	for _, id := range r.remote[f.ID] {
		if node.find(id) == nil {
			children = append(children, frameTree{Frame: frame{ID: id, ParentID: f.ID}})
		}
	}
	if len(side.Frames)+max(hosts, len(children)) > 512 {
		return errors.New("单侧文档数量超过 512，请精简页面后重试")
	}
	for range hosts - len(children) {
		side.Frames = append(side.Frames, FrameInfo{Depth: depth, Status: "loading", Reason: "尚未关联文档，请待加载完成后重试"})
	}
	for i, child := range children {
		if len(side.Frames) >= 512 {
			return errors.New("单侧文档数量超过 512，请精简页面后重试")
		}
		if err := r.check(); err != nil {
			return err
		}
		c := child.Frame
		if c.ParentID != f.ID {
			return errFrameChange
		}
		owner, err := r.owner(r.ctx, sid, world, c.ID)
		if err == errCommand {
			side.Frames = append(side.Frames, FrameInfo{Depth: depth, Status: "unavailable", Reason: "无法定位框架宿主"})
			continue
		}
		if err != nil {
			return err
		}
		if owner.Hidden {
			r.frames = append(r.frames, inspectedFrame{frame: frame{ID: c.ID, ParentID: c.ParentID}, side: r.side, index: len(side.Frames), status: "hidden"})
			side.Frames = append(side.Frames, FrameInfo{Depth: depth, Status: "hidden", Reason: "隐藏或零尺寸"})
			continue
		}
		childSession := sid
		if i >= len(node.ChildFrames) {
			childSession, child, err = r.attach(c.ID, f.ID)
			if err == errCommand {
				side.Frames = append(side.Frames, FrameInfo{Depth: depth, Status: "unavailable", Reason: "跨进程框架暂不可用"})
				continue
			}
			if err != nil {
				return err
			}
		}
		if err = r.walk(side, childSession, child, owner, depth, main, row.Source); err != nil {
			return err
		}
	}
	return nil
}
