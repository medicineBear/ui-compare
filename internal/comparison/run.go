package comparison

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

type Progress struct {
	Stage   string `json:"stage"`
	Percent int    `json:"percent"`
}

func Run(ctx context.Context, o Options, notify func(Progress)) (*Result, error) {
	return runTask(ctx, o, notify, nil)
}

// Produce writes already-redacted v1 snapshots in a fresh run directory.
// Its errors and progress are shown to users and must contain no private data.
type Produce func(ctx context.Context, dir string, update func(string, int) error) error

func RunCapture(ctx context.Context, output string, threshold int, notify func(Progress), produce Produce) (*Result, error) {
	return RunCaptureTo(ctx, Options{Output: output, Threshold: threshold}, notify, produce)
}

func RunCaptureTo(ctx context.Context, dest Options, notify func(Progress), produce Produce) (*Result, error) {
	if produce == nil {
		return nil, errors.New("缺少采集任务")
	}
	return runTask(ctx, Options{Mode: "capture", Output: dest.Output, Folder: dest.Folder, Threshold: dest.Threshold}, notify, produce)
}

func runTask(ctx context.Context, o Options, notify func(Progress), produce Produce) (*Result, error) {
	start := time.Now()
	if o.Threshold < 0 || o.Threshold > 255 {
		return nil, errors.New("阈值应在 0 至 255 之间")
	}
	if o.Mode != "images" && o.Mode != "demo" && o.Mode != "replay" && produce == nil {
		return nil, errors.New("请选择离线对比方式")
	}
	dir, err := newRun(o)
	if err != nil {
		return nil, err
	}
	r := &Result{Dir: dir, Run: filepath.Base(dir), Scenario: o.Mode, Status: "running", Verdict: "unknown",
		Threshold: o.Threshold, Engine: "Go", Errors: []string{}, Regions: []*Row{},
		ScrollCoverage: map[string]ProgressCount{}, ManualPairs: map[string]string{},
		SingleCounts: map[string]int{"added": 0, "removed": 0, "ambiguous": 0},
		Inventory:    map[string][]any{}, SkippedFrames: map[string][]SkippedFrame{}, ValueMasks: map[string]*MaskStats{}}
	progress := Progress{}
	progressPath := filepath.Join(dir, "progress.json")
	update := func(stage string, percent int) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		progress = Progress{stage, percent}
		if notify != nil {
			notify(progress)
		}
		return saveJSON(progressPath, progress)
	}
	err = execute(ctx, o, r, update, produce)
	r.Elapsed = time.Since(start).Seconds()
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		r.Status = "failed"
		if errors.Is(err, context.Canceled) {
			r.Status = "cancelled"
			err = errors.New("操作者取消")
		}
		r.ComparisonStatus, r.Verdict = r.Status, "unknown"
		r.Errors = append(r.Errors, err.Error())
	} else {
		progress.Percent = 100
	}
	progress.Stage = r.Status
	if render(r) != nil {
		err = errWrite
		r.Status, r.ComparisonStatus, r.Verdict = "failed", "failed", "unknown"
		r.Errors = append(r.Errors, errWrite.Error())
		progress.Stage = r.Status
	}
	if saveJSON(filepath.Join(dir, "manifest.json"), r) != nil || saveJSON(progressPath, progress) != nil {
		return r, errWrite
	}
	return r, err
}

func execute(ctx context.Context, o Options, r *Result, update func(string, int) error, produce Produce) error {
	for _, name := range []string{"before", "after", "diff"} {
		if os.Mkdir(filepath.Join(r.Dir, name), 0700) != nil {
			return errWrite
		}
	}
	if err := update("准备对比任务", 5); err != nil {
		return err
	}
	if produce != nil {
		if err := produce(ctx, r.Dir, func(stage string, n int) error { return update(stage, 5+min(100, max(n, 0))*29/100) }); err != nil {
			return err
		}
	} else if o.Mode == "replay" {
		if err := replay(ctx, o.Source, r.Dir); err != nil {
			return err
		}
		if o.Pairs != nil {
			if err := saveJSON(filepath.Join(r.Dir, "pairings.json"), map[string]any{"pairs": o.Pairs}); err != nil {
				return err
			}
		}
	} else if err := generate(ctx, o, r.Dir); err != nil {
		return err
	}
	if err := update("核对快照与配对记录", 35); err != nil {
		return err
	}
	if err := compare(ctx, r, update); err != nil {
		return err
	}
	if err := update("生成离线报告", 98); err != nil {
		return err
	}
	return filepath.WalkDir(r.Dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return errors.New("无法读取证据目录")
		}
		if filepath.Ext(path) == ".png" && entry.Type().IsRegular() {
			info, err := entry.Info()
			if err != nil {
				return errors.New("无法读取证据大小")
			}
			r.EvidenceBytes += info.Size()
		}
		return ctx.Err()
	})
}
