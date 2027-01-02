package edge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"reflect"
	"time"

	"ui-compare/internal/capture"
	"ui-compare/internal/comparison"
)

type CaptureOptions struct {
	Access
	capture.MaskOptions
	Scope, Output string
	Folder        *comparison.RunFolder
	Threshold     int
	Config        *capture.Config
	Auto          bool
	Preview       *Preview
	OnDiscovery   func(Discovery)
}

type updateFunc func(stage string, percent int) error

// captureDiagnostics returns the per-side summary of abnormal capture rounds:
// every region whose first attempt did not complete cleanly, with its attempt
// history and selected round. It mirrors the legacy capture-diagnostics.json.
func captureDiagnostics(snap *comparison.CaptureSnapshot) map[string]any {
	if snap == nil {
		return nil
	}
	diag := map[string]any{}
	for name, item := range snap.Regions {
		if item == nil || len(item.Attempts) == 0 {
			continue
		}
		var attempts []struct {
			Reason string `json:"reason"`
		}
		if json.Unmarshal(item.Attempts, &attempts) != nil || len(attempts) == 0 || attempts[0].Reason == "完成" {
			continue
		}
		diag[name] = map[string]any{"attempts": item.Attempts, "selectedAttempt": item.Selected}
	}
	if len(diag) == 0 {
		return nil
	}
	return diag
}

// saveAbortRecords preserves redacted per-side diagnostics and errors when a
// run aborts, matching the legacy errors.json written on StopRun or cancel.
// No page text, title or other sensitive data is ever recorded here.
func (c *collection) saveAbortRecords(dir string, snap *comparison.CaptureSnapshot) {
	if snap == nil {
		return
	}
	sideDir := filepath.Join(dir, snap.Side)
	if len(snap.Errors) > 0 {
		_ = c.saveRecord(sideDir, "errors.json", snap.Errors)
	}
	if diag := captureDiagnostics(snap); diag != nil {
		_ = c.saveRecord(sideDir, "capture-diagnostics.json", diag)
	}
}

// Saved evidence always comes from a new, guarded sample. No preview PNG
// can be promoted to a viewport or a tile by a caller.
func (p *livePage) viewport(opts capture.MaskOptions) (*image.NRGBA, capture.Geometry, []int, error) {
	r := p.doc.run
	measure := func() (capture.Geometry, error) {
		if p.scope.root != "" {
			return p.doc.measure(p.scope.root)
		}
		w, h := r.env.Width, r.env.Height
		return capture.Geometry{Window: [2]int{w, h}, Clip: [4]int{0, 0, w, h}}, nil
	}
	for range 3 {
		g, err := measure()
		if err != nil {
			return nil, g, nil, err
		}
		clip := bounds(g.Clip)
		img, hits, err := p.stable(opts, clip, nil)
		if err != nil {
			return nil, g, nil, err
		}
		after, err := measure()
		if err != nil {
			return nil, g, nil, err
		}
		if reflect.DeepEqual(g, after) {
			return img.SubImage(clip).(*image.NRGBA), g, hits, nil
		}
	}
	return nil, capture.Geometry{}, nil, capture.ErrUnstable
}

func (c *collection) initial(i int, dir string, snap *comparison.CaptureSnapshot) ([]int, error) {
	page := c.pages[i]
	if err := page.activate(); err != nil {
		return nil, err
	}
	img, g, hits, err := page.viewport(c.config.MaskOptions)
	if err != nil {
		return nil, err
	}
	size := []int{img.Rect.Dx(), img.Rect.Dy()}
	tile := comparison.CaptureTile{File: "viewport.png", Corners: g.Corners, Clip: g.Clip[:]}
	entry := &comparison.CaptureRegion{Size: size, Tiles: []comparison.CaptureTile{tile}, Issues: []string{}}
	key := "初始视口"
	if page.scope.root != "" {
		key = "弹窗视口"
		entry.Bounds = g.Bounds[:]
		if [2]int(size) != g.Window {
			entry.Issues = append(entry.Issues, "弹窗被视口裁剪")
		}
	}
	if err = c.guard(); err != nil {
		return nil, err
	}
	if err = comparison.SaveTileContext(c.task, dir, tile.File, img); err != nil {
		return nil, err
	}
	snap.Regions[key] = entry
	return hits, nil
}

func (el element) bringIntoView() error {
	for {
		if err := el.doc.run.check(); err != nil {
			return err
		}
		err := el.doc.value(el.id, `function(){
		  if (!this.isConnected || !this.checkVisibility({opacityProperty:true,visibilityProperty:true})) throw Error();
		  if (this !== document.scrollingElement) this.scrollIntoView({behavior:'instant',block:'nearest',inline:'nearest'});
		  return true
		}`, nil)
		if err != nil {
			return err
		}
		if el.doc.parent == nil {
			return nil
		}
		el = element{el.doc.parent, el.doc.owner}
	}
}

// Re-resolve in each original document's isolated world. A selector may
// move or become ambiguous while the old node stays visible and connected.
// Compare DOM references there, never CDP object ID strings.
func (p *livePage) verifyRegion(t *regionTarget) error {
	if t == nil { // Initial viewport or selection preview, guarded by verifyScope.
		return nil
	}
	inside, err := p.contains(t.element)
	if err != nil {
		return err
	}
	if !inside {
		return errDialog
	}
	fn := `function(css,structural){
		return this.isConnected && (` + capture.Locate + `)(css,structural?[document]:undefined)===this &&
			this.checkVisibility({opacityProperty:true,visibilityProperty:true})
	}`
	el, selector := t.element, t.selector
	for i := len(t.frames); ; i-- {
		if err := el.doc.run.check(); err != nil {
			return err
		}
		var same bool
		if err := el.doc.value(el.id, fn, &same, selector, t.structural); err != nil {
			return err
		}
		if !same {
			return errLocate
		}
		if i == 0 {
			if el.doc != p.doc {
				return errFrameChange
			}
			return nil
		}
		if el.doc.parent == nil {
			return errFrameChange
		}
		el, selector = element{el.doc.parent, el.doc.owner}, t.frames[i-1]
	}
}

// A local measurement failure may leave a partial report. Session changes,
// failed masks, failed writes and cancellation are fatal for the entire run.
type localFailure struct{ error }

func localError(err error) error {
	if err == nil || err == errLost || err == errFrameChange || err == errDialog || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return localFailure{err}
}

func (c *collection) scanRegion(i, index int, t planned, dir string, budget *int, update updateFunc, percent int) (entry *comparison.CaptureRegion, hits []int, err error) {
	if t.meta.Skip != "" {
		return nil, nil, localFailure{errLocate}
	}
	page := c.pages[i]
	target := &t.regionTarget
	guard := func() error {
		if err := c.guard(); err != nil {
			return err
		}
		return localError(page.verifyRegion(target))
	}
	if err = guard(); err != nil {
		return
	}
	if err = t.bringIntoView(); err != nil {
		return nil, nil, localError(err)
	}
	if err = guard(); err != nil {
		return
	}
	undo, err := t.doc.ref(t.id, capture.HideOverlayJS)
	if err != nil {
		return nil, nil, localError(err)
	}
	defer func() {
		var ok bool
		e := t.doc.value(undo, "function(){return this()}", &ok)
		if e == errLost {
			err = e
		} else if (!ok || e != nil) && (err == nil || errors.As(err, new(localFailure))) {
			err = errors.New("未能恢复临时滚动条设置，请核对现场")
		}
	}()
	round := 0
	diagnostics := 0
	var attempts [3][]int
	var progressErr error
	plan := capture.TilePlan{Insets: t.insets, Virtual: t.virtual, Single: t.single, MaxTiles: c.config.MaxTiles, Budget: budget}
	source := capture.TileSource{
		Scroll: func(ctx context.Context, x, y int) error {
			if progressErr != nil {
				return progressErr
			}
			if err := guard(); err != nil {
				return err
			}
			if err := t.doc.value(t.id, capture.ScrollJS, nil, x, y); err != nil {
				return localError(err)
			}
			return c.wait(70 * time.Millisecond)
		},
		Measure: func(ctx context.Context) (capture.Geometry, error) {
			if progressErr != nil {
				return capture.Geometry{}, progressErr
			}
			if err := page.verifyRegion(target); err != nil {
				return capture.Geometry{}, localError(err)
			}
			g, err := t.measure()
			return g, localError(err)
		},
		Shot: func(ctx context.Context, g capture.Geometry) (*image.NRGBA, error) {
			img, ids, err := page.stable(c.config.MaskOptions, bounds(g.Clip), target)
			if err == nil {
				attempts[round] = append(attempts[round], ids...)
			}
			return img, err
		},
		OnTile: func(n, k int) {
			round = n - 1
			progressErr = update(fmt.Sprintf("%s · 区域 %d/%d · 第 %d 轮 · 分块 %d", titles[i], index+1, len(c.plans[i]), n, k), percent)
		},
		OnAttempt: func(best *comparison.CaptureRegion) error {
			diagnostics++
			return c.saveRecord(dir, fmt.Sprintf("region-%03d-round-%d.json", index+1, diagnostics), map[string]any{
				"attempts": best.Attempts, "selectedAttempt": best.Selected,
			})
		},
	}
	entry, err = capture.ScanTiles(c.task, dir, plan, source)
	if entry != nil {
		hits = attempts[entry.Selected-1]
	}
	return entry, hits, err
}

func (c *collection) collect(dir string, update updateFunc) (err error) {
	budget := 1000
	var snaps [2]*comparison.CaptureSnapshot
	var hits [2][]int
	defer func() {
		if err != nil {
			for _, s := range snaps {
				c.saveAbortRecords(dir, s)
			}
		}
	}()
	for i, side := range sides {
		if err := update("采集"+titles[i]+"视口", 10+i*8); err != nil {
			return err
		}
		s := &comparison.CaptureSnapshot{Version: 1, Side: side, Scenario: c.config.Scenario, Env: c.env,
			IgnoreTime: c.config.IgnoreTime, Skipped: c.pages[i].skipped,
			Regions: map[string]*comparison.CaptureRegion{}, Inventory: []any{}, Errors: append([]string{}, c.issues[i]...)}
		for _, f := range c.inventory[i].frameRows {
			s.Inventory = append(s.Inventory, f)
		}
		for _, rule := range c.plans[i] {
			s.Planned = append(s.Planned, rule.key)
		}
		if len(s.Planned) == 0 && len(c.config.Pending) == 0 && !(c.pages[i].scope.root != "" && c.config.DiscoveryIssues != nil) {
			s.Errors = append(s.Errors, "仅采集初始视口，未指定滚动区域")
		}
		var err error
		hits[i], err = c.initial(i, filepath.Join(dir, side), s)
		if err != nil {
			return err
		}
		budget--
		snaps[i] = s
	}
	total := len(c.plans[0]) + len(c.plans[1])
	done := 0
	for i, side := range sides {
		if err := c.pages[i].activate(); err != nil {
			return err
		}
		for index, t := range c.plans[i] {
			pct := 25 + 73*done/total
			done++
			if budget <= 0 {
				snaps[i].Errors = append(snaps[i].Errors, "达到任务分块上限，剩余区域未采集")
				break
			}
			entry, used, err := c.scanRegion(i, index, t, filepath.Join(dir, side), &budget, update, pct)
			if err != nil {
				if !errors.As(err, new(localFailure)) {
					return err
				}
				if err := c.guard(); err != nil {
					return err
				}
				snaps[i].Errors = append(snaps[i].Errors, t.key+" 采集失败，请检查锚点、可见性和容器变换")
				continue
			}
			snaps[i].Regions[t.key] = entry
			hits[i] = append(hits[i], used...)
		}
	}
	if err := c.guard(); err != nil {
		return err
	}
	for i, s := range snaps {
		s.ValueMasks = c.config.MaskOptions.Stats(hits[i])
		if err := comparison.SaveSnapshotContext(c.task, dir, s); err != nil {
			return err
		}
		if diag := captureDiagnostics(s); diag != nil {
			if err := c.saveRecord(filepath.Join(dir, s.Side), "capture-diagnostics.json", diag); err != nil {
				return err
			}
		}
	}
	return update("已保存脱敏快照", 100)
}

func (m *Manager) Capture(ctx context.Context, opts CaptureOptions, notify func(comparison.Progress)) (*comparison.Result, error) {
	if opts.Preview != nil {
		defer m.Discard(opts.Preview)
	}
	dest := comparison.Options{Output: opts.Output, Folder: opts.Folder, Threshold: opts.Threshold}
	return comparison.RunCaptureTo(ctx, dest, notify, func(ctx context.Context, dir string, update func(string, int) error) error {
		return m.Collect(ctx, opts, dir, update)
	})
}

// Collect writes redacted snapshots into a fresh comparison task. The CLI
// opens its task before login, while desktop Capture creates it after review.
func (m *Manager) Collect(ctx context.Context, opts CaptureOptions, dir string, update func(string, int) error) error {
	timeout := 600
	if opts.Config != nil && opts.Config.Timeout > 0 {
		timeout = min(timeout, opts.Config.Timeout)
	}
	return m.withLive(ctx, opts.Access, time.Duration(timeout)*time.Second, func(r *liveRun) error {
		cfg, err := r.config(opts)
		if err != nil {
			return err
		}
		c := collection{liveRun: r, config: cfg}
		if err := update("核对显示环境、页面和授权范围", 0); err != nil {
			return err
		}
		return r.preserve(func() error {
			if cfg.Scope == "manual" {
				if err := r.manual(opts); err != nil {
					return err
				}
				c.config.Scope, c.config.RequiresDialogSelector = "dialog", true
			} else if err := r.automatic(cfg.Scope, cfg.DialogSelectors()); err != nil {
				// Only the desktop uses standard candidates for mismatch recovery.
				// A configured selector may intentionally target a different node.
				if mismatch, ok := err.(dialogMismatch); ok && opts.Config == nil && r.check() == nil {
					if e := r.diagnose(r.ctx, opts.Pair); e == errLost {
						return e
					} else if e != nil {
						return errors.New(err.Error() + "。" + errDiagnosis.Error())
					} else if r.state.Diagnosis != nil {
						r.state.Diagnosis.Mismatch = mismatch.Error()
					}
				}
				return err
			}
			if err := c.preflight(); err != nil {
				return err
			}
			if opts.Auto || cfg.Regions == nil {
				if err := update("识别框架和配对滚动区域", 5); err != nil {
					return err
				}
				if err := c.discover(); err != nil {
					return err
				}
				if cfg.Scope == "manual" {
					if err := c.confirm(dir, opts.Preview); err != nil {
						return err
					}
				}
				if err := c.exportDiscovery(dir, opts.OnDiscovery); err != nil {
					return err
				}
			} else if err := c.configured(); err != nil {
				return err
			}
			return c.collect(dir, update)
		})
	})
}
