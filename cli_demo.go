package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"ui-compare/internal/capture"
	"ui-compare/internal/comparison"
	"ui-compare/internal/edge"
	"ui-compare/internal/fixtures"
)

// CLI 浏览器演示仍需固定的合成配置；与桌面场景列表隔离。
//
//go:embed examples/demo.json
var demoConfig embed.FS

const demoUsage = `
  browser-demo [--headless] [--auto]
  complex-demo [--headless] [--login] [--dialog] [--ignore-time off|seconds|time] [--preview | --match-only]
  两个演示均支持 [--output 输出目录] [--threshold 0..255]。预览不启动 Edge，不能与登录同时使用。`

func runBrowserDemo(ctx context.Context, args []string, out io.Writer) int {
	var d edge.DemoRun
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	f.SetOutput(io.Discard)
	output := f.String("output", "output", "")
	threshold := f.Int("threshold", 12, "")
	f.BoolVar(&d.Headless, "headless", false, "")
	orders := args[0] == "complex-demo"
	var preview bool
	if orders {
		f.BoolVar(&d.Login, "login", false, "")
		f.BoolVar(&d.Dialog, "dialog", false, "")
		f.BoolVar(&preview, "preview", false, "")
		f.BoolVar(&d.MatchOnly, "match-only", false, "")
		f.StringVar(&d.IgnoreTime, "ignore-time", "off", "")
	} else {
		f.BoolVar(&d.Auto, "auto", false, "")
	}
	err := f.Parse(args[1:])
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(out, demoUsage)
		return 0
	}
	if err != nil || f.NArg() != 0 || *output == "" || *threshold < 0 || *threshold > 255 ||
		preview && (d.MatchOnly || d.Login) || orders && !slices.Contains([]string{"off", "seconds", "time"}, d.IgnoreTime) {
		fmt.Fprintln(out, demoUsage)
		return 1
	}
	if !orders {
		data, err := demoConfig.ReadFile("examples/demo.json")
		if err == nil {
			d.Simple, err = capture.ParseConfig(data)
		}
		if err != nil {
			fmt.Fprintln(out, "无法读取内置嵌套框架演示")
			return 1
		}
	}
	if preview || d.MatchOnly {
		return demoArtifacts(ctx, *output, &d, out)
	}
	r, err := comparison.RunCapture(ctx, *output, *threshold, nil, d.Produce)
	if r != nil {
		fmt.Fprintln(out, r.Status, r.Verdict, filepath.Join(r.Dir, "report.html"))
	}
	if err != nil {
		fmt.Fprintln(out, err)
		if r != nil && r.Status == "cancelled" {
			return 130
		}
		return 1
	}
	if orders {
		if !ordersAccepted(r, d.Score) {
			fmt.Fprintln(out, "请核对单侧证据、华东仓固定行列覆盖率和第 7 行变化")
			return 2
		}
		fmt.Fprintln(out, "订单验收通过，已检出华东仓变化")
	} else if r.Status != "complete" || r.ComparisonStatus != "complete" {
		return 2
	}
	return 0
}

func demoArtifacts(ctx context.Context, output string, d *edge.DemoRun, out io.Writer) int {
	base, err := filepath.Abs(output)
	if err == nil {
		err = os.MkdirAll(base, 0700)
	}
	var dir string
	if err == nil {
		dir, err = os.MkdirTemp(base, "UICompare-")
	}
	if err != nil {
		fmt.Fprintln(out, "无法创建演示目录")
		return 1
	}
	fmt.Fprintln(out, "任务目录", dir)
	if d.MatchOnly {
		err = d.Produce(ctx, dir, func(string, int) error { return ctx.Err() })
	} else if err = ctx.Err(); err == nil {
		err = fixtures.Export(dir, d.Dialog)
	}
	if err != nil || ctx.Err() != nil {
		state, code := "failed", 1
		if ctx.Err() == context.Canceled || errors.Is(err, context.Canceled) {
			state, code = "cancelled", 130
			fmt.Fprintln(out, "操作者取消")
		} else {
			fmt.Fprintln(out, errors.Join(err, ctx.Err()))
		}
		if recordDemoStop(dir, state) != nil {
			fmt.Fprintln(out, "无法保存演示终态，请检查任务目录")
		}
		return code
	}
	if d.MatchOnly {
		fmt.Fprintln(out, filepath.Join(dir, "matching.html"))
	} else {
		fmt.Fprintln(out, filepath.Join(dir, "before.html"))
		fmt.Fprintln(out, filepath.Join(dir, "after.html"))
	}
	return 0
}

// Preview and match-only skip the comparison engine. Record their terminal
// state without raw errors, overwriting files or removing partial evidence.
func recordDemoStop(dir, state string) error {
	f, err := os.OpenFile(filepath.Join(dir, "manifest.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(map[string]any{
		"scenario": "complex-demo", "run": filepath.Base(dir), "status": state,
		"comparisonStatus": state, "verdict": "unknown", "regions": []any{},
	})
	return errors.Join(err, f.Close())
}

// The main dashboard intentionally retains six single-sided items for
// review. Passing the benchmark must not change the report's review status.
func ordersAccepted(r *comparison.Result, score fixtures.Score) bool {
	want := map[string]int{"added": 1, "removed": 1, "ambiguous": 4}
	if score.Dialog {
		want = map[string]int{"added": 0, "removed": 0, "ambiguous": 0}
	}
	if !score.Passed || r.Status != "complete" || !maps.Equal(r.SingleCounts, want) {
		return false
	}
	var east string
	for _, match := range score.Correct {
		if match.Before == "east" {
			east = match.Key
		}
	}
	for _, row := range r.Regions {
		if east == "" || row.Key != east || row.Changed == nil || *row.Changed <= 0 || len(row.Boxes) == 0 {
			continue
		}
		// orders.css fixes the header at 30 px, body rows at 31 px and
		// the fourth column at x=322..430 (rounded outwards). Glyph
		// metrics vary; require the changed components inside that cell.
		const top = 30 + 6*31
		for _, b := range row.Boxes {
			if b[0] < 322 || b[1] < top || b[2] <= 0 || b[3] <= 0 || b[0]+b[2] > 430 || b[1]+b[3] > top+31 {
				return false
			}
		}
		for _, side := range []string{"before", "after"} {
			e := row.Sides[side]
			if e == nil || !slices.Equal(e.Size, []int{644, 278}) || !slices.Equal(e.Insets, []int{108, 30, 0, 0}) {
				return false
			}
			f := e.Fixed
			if f == nil || !f.Included || f.Coverage == nil || *f.Coverage != 1 || f.Corners.Total != 3240 || f.Corners.Covered != 3240 {
				return false
			}
		}
		return true
	}
	return false
}
