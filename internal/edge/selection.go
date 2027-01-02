package edge

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"reflect"
	"slices"
	"sync/atomic"
	"time"

	"ui-compare/internal/capture"
	"ui-compare/internal/comparison"
)

type selectionInfo struct {
	Revision   int    `json:"revision"`
	Tag        string `json:"tag"`
	Bounds     [4]int `json:"bounds"`
	Size       [2]int `json:"size"`
	Visible    [2]int `json:"visibleSize"`
	Frames     int    `json:"frames"`
	Regions    int    `json:"regions"`
	Detected   int    `json:"detectedRegions"`
	Clipped    bool   `json:"clipped"`
	Incomplete bool   `json:"incomplete"`
}

type previewCheck struct {
	At         time.Time                `json:"at"`
	Action     string                   `json:"action"`
	Side       string                   `json:"side,omitempty"`
	Warnings   []string                 `json:"warnings"`
	Selections map[string]selectionInfo `json:"selections"`
}

// Only public geometry and warnings travel to the desktop. References stay
// in the original page sessions, separate from temporary sampling objects.
type Preview struct {
	Revision uint64        `json:"revision"`
	At       int64         `json:"at"`
	Review   string        `json:"review"`
	Before   selectionInfo `json:"before"`
	After    selectionInfo `json:"after"`
	Warnings []string      `json:"warnings"`
	Note     string        `json:"note,omitempty"`
	group    string
	nodes    [2]objectID
	images   [2][]byte
	checks   []previewCheck
	opts     CaptureOptions
}

var previewRevision atomic.Uint64
var errSelection = errors.New("选区已失效，请重新点选并核对预览")

func (v *Preview) Image(side string) []byte {
	if i := slices.Index(sides[:], side); i >= 0 {
		return v.images[i]
	}
	return nil
}

func (s *session) releaseSelection(ctx context.Context, group string) error {
	for _, d := range s.bound {
		if err := s.call(ctx, d.sessionID, "Runtime.releaseObjectGroup", map[string]string{"objectGroup": group}, nil); err == errLost {
			return err
		}
	}
	return nil
}

func (m *Manager) Discard(v *Preview) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.active; v != nil && s != nil && s.selection == v {
		s.selection = nil
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if s.releaseSelection(ctx, v.group) == errLost {
			m.disconnect()
		}
	}
}

func (p *livePage) pick(title, group string) (cancelled bool, err error) {
	if err = p.activate(); err != nil {
		return
	}
	d := p.doc
	id, err := d.ref("", "function(side){return ("+capture.Picker+")(side)}", title)
	if err != nil {
		return false, err
	}
	defer func() {
		e := d.value(id, "function(){this.dispose();return true}", nil)
		if e == errLost || err == nil && e != nil {
			err = e
		}
	}()
	deadline := time.Now().Add(120 * time.Second)
	for n := 0; time.Now().Before(deadline); n++ {
		if err = d.run.wait(120 * time.Millisecond); err != nil {
			return false, err
		}
		if n%8 == 0 {
			if err = d.run.guard(); err != nil {
				return false, err
			}
		}
		var status string
		if err = d.value(id, "function(){return this.status}", &status); err != nil {
			return false, err
		}
		switch status {
		case "waiting":
			continue
		case "cancelled":
			return true, nil
		case "picked":
			node, e := d.ref(id, "function(){return this.root}")
			if e != nil {
				return false, e
			}
			return false, p.bindScope("", node, group)
		default:
			return false, errSelection
		}
	}
	return true, nil
}

func previewImage(src *image.NRGBA) ([]byte, error) {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	scale := min(1.0, 960.0/float64(w), 640.0/float64(h))
	tw, th := max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	for y := range th {
		for x := range tw {
			c := src.NRGBAAt(src.Rect.Min.X+x*w/tw, src.Rect.Min.Y+y*h/th)
			if c == (color.NRGBA{255, 0, 251, 255}) {
				c = color.NRGBA{210, 216, 224, 255}
			}
			dst.SetRGBA(x, y, color.RGBA(c))
		}
	}
	var b bytes.Buffer
	if png.Encode(&b, dst) != nil {
		return nil, errors.New("无法生成脱敏预览")
	}
	return b.Bytes(), nil
}

func safeElementTag(tag string) string {
	// A custom element name can include business identifiers.
	switch tag {
	case "section", "article", "dialog", "div", "main", "iframe", "table", "aside", "form", "span", "button":
		return tag
	default:
		return "其他元素"
	}
}

func selectionDetails(p *livePage, g capture.Geometry, in inventory, revision int) selectionInfo {
	clip := bounds(g.Clip)
	info := selectionInfo{Revision: revision, Tag: safeElementTag(p.scope.tag), Bounds: g.Bounds, Size: g.Window,
		Visible: [2]int{clip.Dx(), clip.Dy()}, Frames: in.frames, Detected: len(in.items)}
	for _, target := range in.items {
		if target.meta.Skip == "" {
			info.Regions++
		}
	}
	info.Incomplete = info.Regions != info.Detected
	info.Clipped = info.Size != info.Visible
	return info
}

func selectionWarnings(a, b selectionInfo) []string {
	warnings := []string{}
	for i, item := range []selectionInfo{a, b} {
		if min(item.Size[0], item.Size[1]) < 50 {
			warnings = append(warnings, titles[i]+"选区过小，请确认是否选中了完整区域")
		}
		if item.Clipped {
			warnings = append(warnings, titles[i]+"选区仅部分可见")
		}
		if item.Incomplete {
			warnings = append(warnings, titles[i]+"有跳过的滚动区域")
		}
	}
	if a.Tag != b.Tag {
		warnings = append(warnings, "两侧选中的元素类型不同")
	}
	if a.Frames+b.Frames+a.Detected+b.Detected == 0 {
		warnings = append(warnings, "均未发现框架和滚动区域，请核对选区")
	}
	w, h, x, y := a.Size[0], a.Size[1], b.Size[0], b.Size[1]
	if 2*max(w, x) >= 3*min(w, x) || 2*max(h, y) >= 3*min(h, y) || max(w*h, x*y) >= 2*min(w*h, x*y) {
		warnings = append(warnings, "两侧选区尺寸差异较大")
	}
	if a.Frames != b.Frames || a.Regions != b.Regions {
		warnings = append(warnings, "两侧框架或滚动区域数量不同")
	}
	return warnings
}

func (m *Manager) Preview(ctx context.Context, opts CaptureOptions, old *Preview, side string, notify func(comparison.Progress)) (*Preview, error) {
	if opts.Scope != "manual" || opts.Config != nil || opts.Preview != nil || (old == nil && side != "") ||
		(old != nil && (!slices.Contains(sides[:], side) || !reflect.DeepEqual(opts, old.opts))) {
		return nil, errSelection
	}
	v := &Preview{Review: opts.Review, group: rand.Text(), opts: opts}
	if old != nil {
		v.group = old.group
		v.checks = slices.Clone(old.checks)
	}
	report := func(stage string, n int) {
		if notify != nil {
			notify(comparison.Progress{Stage: stage, Percent: n})
		}
	}
	err := m.withLive(ctx, opts.Access, 5*time.Minute, func(r *liveRun) (err error) {
		if r.selection != old {
			return errSelection
		}
		defer func() {
			if err != nil && old == nil && err != errLost {
				if e := r.releaseSelection(r.ctx, v.group); e == errLost {
					err = e
				}
			}
		}()
		action := "initial"
		revisions := [2]int{1, 1}
		if old != nil {
			action = "repick"
			revisions = [2]int{old.Before.Revision, old.After.Revision}
			for i, page := range r.pages {
				if err := page.useScope(old.nodes[i]); err != nil {
					return err
				}
			}
			if err := r.guard(); err != nil {
				return err
			}
		}
		err = r.preserve(func() error {
			for i, p := range r.pages {
				if side != "" && side != sides[i] {
					continue
				}
				report(fmt.Sprintf("请在 Edge 点选%s区域，按 Esc 取消", titles[i]), 10+i*30)
				cancelled, err := p.pick(titles[i], v.group)
				if err != nil {
					return err
				}
				if cancelled {
					if old == nil {
						return errors.New("点选已取消或超时")
					}
					action = "cancelRepick"
					v.Note = "已取消重选，保留原选区并重新生成两侧预览"
				} else if old != nil {
					revisions[i]++
				}
			}
			for i, p := range r.pages {
				report("检查"+titles[i]+"选区并生成脱敏预览", 70+i*15)
				if err := p.activate(); err != nil {
					return err
				}
				in, err := p.discover()
				if err != nil {
					return err
				}
				img, g, _, err := p.viewport(opts.MaskOptions)
				if err != nil {
					return err
				}
				v.nodes[i] = p.scope.expected
				v.images[i], err = previewImage(img)
				if err != nil {
					return err
				}
				info := selectionDetails(p, g, in, revisions[i])
				if i == 0 {
					v.Before = info
				} else {
					v.After = info
				}
			}
			return r.guard()
		})
		if err != nil {
			return err
		}
		v.Warnings = selectionWarnings(v.Before, v.After)
		now := time.Now()
		v.At = now.UnixMilli()
		v.Revision = previewRevision.Add(1)
		v.checks = append(v.checks, previewCheck{At: now, Side: side, Action: action, Warnings: v.Warnings,
			Selections: map[string]selectionInfo{"before": v.Before, "after": v.After}})
		r.selection = v
		return nil
	})
	if err != nil {
		m.Discard(v)
		return nil, err
	}
	return v, nil
}

func (r *liveRun) manual(opts CaptureOptions) error {
	v := opts.Preview
	opts.Preview = nil
	if v == nil || r.selection != v || !reflect.DeepEqual(opts, v.opts) {
		return errSelection
	}
	for i, p := range r.pages {
		if err := p.useScope(v.nodes[i]); err != nil {
			return err
		}
	}
	return r.guard()
}

func (c *collection) confirm(dir string, v *Preview) error {
	for i, info := range [2]selectionInfo{v.Before, v.After} {
		p := c.pages[i]
		g, err := p.doc.measure(p.scope.root)
		if err != nil {
			return err
		}
		if selectionDetails(p, g, c.inventory[i], info.Revision) != info {
			return errSelection
		}
	}
	decision := "confirm"
	if len(v.Warnings) > 0 {
		decision = "continueWithWarnings"
	}
	repicks := 0
	for _, check := range v.checks {
		if check.Action == "repick" {
			repicks++
		}
	}
	return c.saveRecord(dir, "precheck.json", map[string]any{"checks": v.checks, "repickCount": repicks, "confirmedAt": time.Now(), "decision": decision})
}
