package edge

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"ui-compare/internal/capture"
	"ui-compare/internal/fixtures"
)

// DemoRun owns its temporary site and browser. It never accepts an external
// session or uses the entry URLs from the embedded simple scenario.
type DemoRun struct {
	Simple                                   *capture.Config // nil selects the orders fixture
	Headless, Auto, Login, Dialog, MatchOnly bool
	IgnoreTime                               string
	Score                                    fixtures.Score
}

// Produce runs inside comparison.RunCapture, except for match-only runs
// which deliberately stop before sampling or creating comparison artifacts.
func (d *DemoRun) Produce(ctx context.Context, dir string, update func(string, int) error) error {
	if err := update("启动本机合成页面与临时 Edge", 0); err != nil {
		return err
	}
	site, err := fixtures.New(d.Simple == nil, d.Login, d.Dialog)
	if err != nil {
		return err
	}
	defer site.Close()
	m, access, err := StartDemo(ctx, site, d.Headless)
	if err != nil {
		return err
	}
	defer m.Shutdown()
	opts := CaptureOptions{Access: access, Auto: d.Auto}
	if d.Simple != nil {
		cfg := *d.Simple
		cfg.Before, cfg.After, cfg.Allow = site.Before, site.After, site.Allow
		opts.Config = &cfg
		return m.Collect(ctx, opts, dir, update)
	}

	title := capture.Target{Selector: "h1"}
	cfg := capture.Config{Scenario: "orders-complex", Scope: "page", Before: site.Before, After: site.After, Allow: site.Allow,
		State: &capture.Rule{Before: title, After: title}, MaxTiles: 100, Timeout: 600,
		MaskOptions: capture.MaskOptions{IgnoreTime: d.IgnoreTime}}
	if d.Dialog {
		cfg.Scope = "dialog"
	}
	opts.Config = &cfg
	return m.withLive(ctx, access, 10*time.Minute, func(r *liveRun) error {
		config, err := r.config(opts)
		if err != nil {
			return err
		}
		c := collection{liveRun: r, config: config}
		return r.preserve(func() error {
			if err := r.automatic(cfg.Scope, cfg.DialogSelectors()); err != nil {
				return err
			}
			if err := c.preflight(); err != nil {
				return err
			}
			if d.Login {
				if err := c.checkDemoLogin(dir, site.Steps()); err != nil {
					return err
				}
			}
			if err := update("识别框架并验收订单配对", 5); err != nil {
				return err
			}
			if err := c.discover(); err != nil {
				return err
			}
			if err := c.saveDiscovery(dir); err != nil {
				return err
			}
			if err := c.config.ExportAuto(dir); err != nil {
				return err
			}
			d.Score, err = c.gradeOrders(dir, d.Dialog)
			if err != nil || d.MatchOnly {
				return err
			}
			// Collect the graded plan itself, without a second discovery.
			return c.collect(dir, update)
		})
	})
}

func (c *collection) checkDemoLogin(dir string, steps map[string][]string) error {
	passed := slices.Equal(steps["before"], []string{"login", "home", "orders"}) &&
		slices.Equal(steps["after"], []string{"login", "orders"}) &&
		c.pages[0].baseline == "订单处理中心" && c.pages[1].baseline == "订单处理中心"
	if err := c.saveRecord(dir, "login.json", map[string]any{"passed": passed, "steps": steps}); err != nil {
		return err
	}
	if !passed {
		return errors.New("模拟登录路径不符合预期，请检查 login.json")
	}
	return nil
}

// Only read oracle labels on already matched, synthetic DOM nodes.
func (c *collection) gradeOrders(dir string, dialog bool) (fixtures.Score, error) {
	var truth [2][]string
	for i, in := range c.inventory {
		for _, item := range in.items {
			var value string
			if item.doc != nil && item.id != "" {
				if err := item.doc.value(item.id, `function(){return this.getAttribute("data-oracle")||""}`, &value); err != nil {
					return fixtures.Score{}, err
				}
			}
			truth[i] = append(truth[i], value)
		}
	}
	if err := c.guard(); err != nil {
		return fixtures.Score{}, err
	}
	score := fixtures.Grade(c.pairs, c.pending, truth, dialog)
	c.checkOrderFrames(&score)
	if err := fixtures.SaveScore(dir, score); err != nil {
		return score, err
	}
	if !score.Passed {
		return score, errors.New("订单配对验收失败，请检查 matching.html")
	}
	return score, nil
}

// Count the root too. The dialog contains only the east branch, while the
// dashboard contains both warehouses. Matching can succeed at the wrong depth.
func (c *collection) checkOrderFrames(score *fixtures.Score) {
	paths := 2
	if score.Dialog {
		paths = 1
	}
	for i, depth := range [2]int{3, 4} {
		rows := c.inventory[i].frameRows
		deepest := 0
		for _, row := range rows {
			level, ok := row["depth"].(int)
			if !ok || level < 0 {
				deepest = -1
				break
			}
			deepest = max(deepest, level)
		}
		count := 1 + paths*depth
		if len(rows) != count || deepest != depth {
			score.Passed = false
			score.Issues = append(score.Issues, fmt.Sprintf("%s 框架数量或嵌套深度异常，含根框架 %d 个、最大深度 %d，预期 %d 个、深度 %d", sides[i], len(rows), deepest, count, depth))
		}
	}
}
