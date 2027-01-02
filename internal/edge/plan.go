package edge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"

	"ui-compare/internal/capture"
	"ui-compare/internal/comparison"
)

var sides = [2]string{"before", "after"}
var titles = [2]string{"旧版", "新版"}

type collection struct {
	*liveRun
	config    capture.Config
	inventory [2]inventory
	plans     [2][]planned
	issues    [2][]string
	pairs     []capture.MatchPair
	pending   []capture.Pending
}

func (t regionTarget) target() capture.Target {
	return capture.Target{Frames: t.frames, Selector: t.selector, Insets: t.insets, Virtual: t.virtual}
}

func (p *livePage) locateTarget(target capture.Target) (element, error) {
	doc, err := p.descend(target.Frames)
	if err != nil {
		return element{}, err
	}
	return doc.locate(target.Selector, false)
}

// Validate required masks on both sides before saving the first tile, even
// when the configured selector is in a frame outside the selected dialog.
func (c *collection) preflight() error {
	for i, p := range c.pages {
		for _, rule := range c.config.Masks {
			target := rule.For(sides[i])
			d, err := p.descend(target.Frames)
			if err == errLost {
				return err
			}
			if err != nil {
				return capture.ErrMask
			}
			d.pinOwners(target.Frames, capture.ErrMask)
			d.required = append(d.required, target.Selector)
		}
		if _, err := p.maskPositions(c.config.MaskOptions); err != nil {
			return err
		}
		if c.config.State != nil {
			target := c.config.State.For(sides[i])
			el, err := p.locateTarget(target)
			if err != nil {
				return err
			}
			el.doc.pinOwners(target.Frames, errState)
			p.state, p.stateSelector = &el, target.Selector
			if err = el.doc.value(el.id, "function(){return this.innerText.trim()}", &p.baseline); err != nil {
				return err
			}
			if p.baseline == "" || i == 1 && p.baseline != c.pages[0].baseline {
				return errState
			}
		}
	}
	return c.guard()
}

func (c *collection) addPending(i int, item capture.Pending, target regionTarget) {
	if item.Category == "skipped" {
		c.issues[i] = append(c.issues[i], item.ID+" 未采集，"+item.Reason)
		return
	}
	c.plans[i] = append(c.plans[i], planned{regionTarget: target, key: item.Key,
		single: &comparison.Single{ID: item.ID, Side: item.Side, Category: item.Category}})
}

func (c *collection) discover() error {
	for i, p := range c.pages {
		if err := p.activate(); err != nil {
			return err
		}
		var err error
		c.inventory[i], err = p.discover()
		if err != nil {
			return err
		}
	}
	if err := c.guard(); err != nil {
		return err
	}
	c.pairs, c.pending = capture.Match(c.inventory[0].candidates(), c.inventory[1].candidates())
	// Reusing this discovery must require the same scope, even if the
	// original request let the paired pages decide it automatically.
	c.config.Scope = "page"
	if c.pages[0].scope.root != "" {
		c.config.Scope = "dialog"
	}
	c.config.Regions = []capture.Rule{}
	c.config.Pending = []capture.ConfigPending{}
	c.config.DiscoveryIssues = []string{}
	for _, pair := range c.pairs {
		left, right := c.inventory[0].items[pair.Before], c.inventory[1].items[pair.After]
		c.config.Regions = append(c.config.Regions, capture.Rule{Key: pair.Key, Before: left.target(), After: right.target(), Match: pair.Match, Candidates: pair.Candidates})
		c.plans[0] = append(c.plans[0], planned{regionTarget: left, key: pair.Key})
		c.plans[1] = append(c.plans[1], planned{regionTarget: right, key: pair.Key})
	}
	for _, item := range c.pending {
		i := slices.Index(sides[:], item.Side)
		t := c.inventory[i].items[item.Index]
		c.config.Pending = append(c.config.Pending, capture.ConfigPending{Pending: item, Target: t.target()})
		c.addPending(i, item, t)
	}
	return nil
}

func (c *collection) configured() error {
	for i, p := range c.pages {
		resolve := func(t capture.Target) (regionTarget, error) {
			el, err := p.locateTarget(t)
			if err == errLocate {
				return regionTarget{meta: capture.Candidate{Skip: errLocate.Error()}}, nil
			}
			if err != nil {
				return regionTarget{}, err
			}
			inside, err := p.contains(el)
			if err != nil {
				return regionTarget{}, err
			}
			if !inside {
				return regionTarget{}, errors.New("配置区域位于选定范围之外")
			}
			return regionTarget{element: el, insets: t.Insets, virtual: t.Virtual, frames: t.Frames, selector: t.Selector}, nil
		}
		c.issues[i] = slices.Clone(c.config.DiscoveryIssues)
		for _, rule := range c.config.Regions {
			target, err := resolve(rule.For(sides[i]))
			if err != nil {
				return err
			}
			c.plans[i] = append(c.plans[i], planned{regionTarget: target, key: rule.Key})
		}
		for _, item := range c.config.Pending {
			if item.Side != sides[i] {
				continue
			}
			var target regionTarget
			if item.Category != "skipped" {
				var err error
				target, err = resolve(item.Target)
				if err != nil {
					return err
				}
			}
			c.addPending(i, item.Pending, target)
		}
	}
	return c.guard()
}

// Metadata is generated only in a new private task directory. Avoid exposing
// paths, CDP identifiers, business text, URLs, arbitrary selectors or mask expressions.
func (c *collection) saveRecord(dir, name string, v any) error {
	errSave := errors.New("无法保存采集记录，请检查输出目录")
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return errSave
	}
	task := context.Background()
	if c.liveRun != nil && c.scan != nil && c.scan.task != nil {
		task = c.scan.task
	}
	root, err := comparison.OutputRoot(task, dir)
	if err != nil {
		return err
	}
	defer root.Close()
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errSave
	}
	_, err = file.Write(data)
	if file.Close() != nil || err != nil {
		return errSave
	}
	return nil
}

func (c *collection) saveDiscovery(dir string) error {
	result := map[string]any{"version": 1, "issueCount": len(c.config.DiscoveryIssues)}
	for i, in := range c.inventory {
		type item struct {
			capture.Candidate
			ID       string   `json:"id"`
			Frame    int      `json:"frame"`
			Frames   []string `json:"frames"`
			Selector string   `json:"selector"`
			Extent   [2]int   `json:"extent"`
			Visible  bool     `json:"visible"`
			Insets   [4]int   `json:"insets"`
			Virtual  bool     `json:"virtual"`
		}
		items := make([]item, len(in.items))
		for j, t := range in.items {
			safe := t.target().Structural()
			if safe.Frames == nil {
				safe.Frames = []string{}
			}
			items[j] = item{Candidate: t.meta, ID: capture.CandidateID(j), Insets: t.insets, Virtual: t.virtual,
				Frame: t.frame, Frames: safe.Frames, Selector: safe.Selector, Extent: t.extent, Visible: t.visible}
		}
		result[sides[i]] = map[string]any{"frames": in.records, "regions": items,
			"skippedCount": in.skipped, "skippedRegions": in.skippedRegions}
	}
	return c.saveRecord(dir, "discovery.json", result)
}

func (r *liveRun) config(opts CaptureOptions) (capture.Config, error) {
	cfg := capture.Config{Scenario: "Edge 现场对比", Before: r.pages[0].tab.address, After: r.pages[1].tab.address,
		Scope: opts.Scope, MaskOptions: opts.MaskOptions, MaxTiles: 100, Timeout: 600}
	if cfg.Scope == "" {
		cfg.Scope = "auto"
	}
	if opts.Config != nil {
		cfg = *opts.Config
		if !capture.SameTarget(r.pages[0].tab.address, cfg.Before) || !capture.SameTarget(r.pages[1].tab.address, cfg.After) {
			return cfg, errors.New("绑定页与配置入口不一致，请核对地址、参数和登录状态")
		}
	}
	for i, side := range []*PageInfo{&r.state.Probe.Before, &r.state.Probe.After} {
		for _, f := range side.Frames {
			if f.Status != "ok" || f.Source == r.pages[i].tab.tab.Origin {
				continue
			}
			if opts.Config != nil && (f.Source == "" || !slices.Contains(cfg.Allow, f.Source)) {
				return cfg, errors.New("配置未授权全部可见框架来源")
			}
			if f.Source != "" && !slices.Contains(cfg.Allow, f.Source) {
				cfg.Allow = append(cfg.Allow, f.Source)
			}
		}
	}
	var err error
	cfg.MaskOptions, err = cfg.MaskOptions.Normalize()
	return cfg, err
}
