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
	if o.Threshold < 0 || o.Threshold > 255 {
		return nil, errors.New("阈值应在 0 至 255 之间")
	}
	if o.Mode != "images" && o.Mode != "demo" && o.Mode != "replay" && o.Mode != "pdf" && produce == nil {
		return nil, errors.New("请选择离线对比方式")
	}
	if o.Mode == "pdf" {
		if err := normalizePDFOptions(&o); err != nil {
			return nil, err
		}
	}
	out, err := newRun(o)
	if err != nil {
		return nil, err
	}
	if out.root != nil {
		defer out.root.Close()
		ctx = context.WithValue(ctx, outputKey{}, out)
	}
	return runInDir(ctx, o, out, notify, produce)
}

// RunLive creates the private task before reading the scene or opening Edge,
// so login, validation and launch failures also have a local failure report.
func RunLive(ctx context.Context, discover bool, output string, threshold int, created func(string), produce Produce) (*Result, error) {
	if produce == nil {
		return nil, errors.New("缺少现场任务")
	}
	o := Options{Mode: "capture", Output: output, Threshold: threshold}
	if discover {
		o.Mode = "discover"
	}
	out, err := newRun(o)
	if err != nil {
		return nil, err
	}
	if out.root != nil {
		defer out.root.Close()
		ctx = context.WithValue(ctx, outputKey{}, out)
	}
	if created != nil {
		created(out.dir)
	}
	return runInDir(ctx, o, out, nil, produce)
}

func runInDir(ctx context.Context, o Options, out *runOutput, notify func(Progress), produce Produce) (*Result, error) {
	start := time.Now()
	dir := out.dir
	r := &Result{Dir: dir, ReportIdentity: out.report, Run: filepath.Base(dir), Scenario: o.Mode, Status: "running", Verdict: "unknown",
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
		return writeJSON(ctx, progressPath, progress)
	}
	err := execute(ctx, o, r, update, produce)
	if out.report != nil && out.report.checkDir() != nil {
		return nil, errLocation
	}
	r.Elapsed = time.Since(start).Seconds()
	if err == nil {
		err = ctx.Err()
	}
	if err == nil && o.Mode == "discover" {
		r.Status = "complete"
		if writeJSON(ctx, progressPath, Progress{"complete", 100}) == nil {
			return r, nil
		}
		err = errWrite
	}
	if err != nil {
		r.Status = "failed"
		if errors.Is(err, context.Canceled) {
			r.Status = "cancelled"
			err = errors.New("操作者取消")
		}
		r.ComparisonStatus, r.Verdict = r.Status, "unknown"
		r.Errors = append(r.Errors, err.Error())
		if o.Mode == "pdf" {
			cleanupPDFEvidence(ctx, dir)
			r.Regions = []*Row{}
			r.EvidenceBytes = 0
		}
	} else {
		progress.Percent = 100
	}
	progress.Stage = r.Status
	if renderErr := render(ctx, r); renderErr != nil {
		err = renderErr
		r.Status, r.ComparisonStatus, r.Verdict = "failed", "failed", "unknown"
		r.Errors = append(r.Errors, errWrite.Error())
		progress.Stage = r.Status
		if o.Mode == "pdf" {
			cleanupPDFEvidence(ctx, dir)
			r.Regions = []*Row{}
			r.EvidenceBytes = 0
		}
	}
	if e := writeJSON(ctx, filepath.Join(dir, "manifest.json"), r); e != nil {
		return r, e
	}
	if e := writeJSON(ctx, progressPath, progress); e != nil {
		return r, e
	}
	return r, err
}

func execute(ctx context.Context, o Options, r *Result, update func(string, int) error, produce Produce) error {
	if o.Threshold < 0 || o.Threshold > 255 {
		return errors.New("阈值应在 0 至 255 之间")
	}
	root, err := OutputRoot(ctx, r.Dir)
	if err != nil {
		return errLocation
	}
	defer root.Close()
	out, _ := ctx.Value(outputKey{}).(*runOutput)
	if out != nil {
		out.children = make(map[string]os.FileInfo, 3)
	}
	for _, name := range []string{"before", "after", "diff"} {
		if root.Mkdir(name, 0700) != nil {
			return errWrite
		}
		if out != nil {
			child, err := root.OpenRoot(name)
			if err != nil {
				return errLocation
			}
			out.children[name], err = rootInfo(child)
			child.Close()
			if err != nil {
				return errLocation
			}
		}
	}
	if err := update("准备对比任务", 5); err != nil {
		return err
	}
	if produce != nil {
		if err := produce(ctx, r.Dir, func(stage string, n int) error { return update(stage, 5+min(100, max(n, 0))*29/100) }); err != nil {
			return err
		}
		if o.Mode == "discover" {
			return nil
		}
	} else if o.Mode == "replay" {
		if err := replay(ctx, o.Source, r.Dir); err != nil {
			return err
		}
		if o.Pairs != nil {
			if err := writeJSON(ctx, filepath.Join(r.Dir, "pairings.json"), map[string]any{"pairs": o.Pairs}); err != nil {
				return err
			}
		}
	} else if o.Mode == "pdf" {
		if err := generatePDF(ctx, o, r.Dir, update); err != nil {
			return err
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
