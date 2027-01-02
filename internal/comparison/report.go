package comparison

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strconv"
)

//go:embed report.html
var reportHTML string

var labels = map[string]string{
	"complete": "完整", "partial": "部分完成", "review": "有单侧区域待复核", "unknown": "结论待定",
	"changed": "发现差异", "no_change": "可比范围内未发现差异", "failed": "失败", "cancelled": "已取消",
	"before": "旧版", "after": "新版", "ambiguous": "配对歧义", "removed": "疑似删除", "added": "疑似新增",
	"off": "关闭", "time": "忽略时间", "seconds": "忽略秒数",
}

// attemptView mirrors the v1 attempt records written by the capture package.
// Only the fields shown in the per-round summary are decoded; number,
// coveredPixels, position and scroll offsets stay in the raw records.
type attemptView struct {
	Before    shapeView `json:"before"`
	After     shapeView `json:"after"`
	Tiles     int       `json:"tiles"`
	Conflicts int       `json:"conflicts"`
	Reason    string    `json:"reason"`
}

type shapeView struct {
	Size   [2]int     `json:"size"`
	Bounds [4]int     `json:"bounds"`
	Window [2]int     `json:"window"`
	Clip   [4]int     `json:"clip"`
	Gutter [2]float64 `json:"gutter"`
}

func describeShape(g shapeView) string {
	return fmt.Sprintf("可视 %d×%d，内容 %d×%d，原点 (%d, %d)，滚动条占位 %s/%s px",
		g.Window[0], g.Window[1], g.Size[0], g.Size[1], g.Bounds[0], g.Bounds[1],
		strconv.FormatFloat(g.Gutter[0], 'f', -1, 64), strconv.FormatFloat(g.Gutter[1], 'f', -1, 64))
}

// captureSummary renders the per-round retry summary, mirroring the legacy
// capture_summary. A single clean first round produces no summary.
func captureSummary(attempts json.RawMessage, selected int) template.HTML {
	var history []attemptView
	if len(attempts) == 0 || json.Unmarshal(attempts, &history) != nil || len(history) == 0 {
		return ""
	}
	if len(history) == 1 && history[0].Reason == "完成" {
		return ""
	}
	var b bytes.Buffer
	b.WriteString(`<details><summary>采集诊断 · 重试 `)
	fmt.Fprintf(&b, "%d", len(history)-1)
	b.WriteString(` 次 · 采用第 `)
	fmt.Fprintf(&b, "%d", selected)
	b.WriteString(` 轮</summary><ol>`)
	for _, a := range history {
		b.WriteString("<li>")
		b.WriteString(template.HTMLEscapeString(a.Reason))
		fmt.Fprintf(&b, " · %d 块 · 冲突 %d px<br>开始 %s<br>结束 %s",
			a.Tiles, a.Conflicts, describeShape(a.Before), describeShape(a.After))
		b.WriteString("</li>")
	}
	b.WriteString("</ol></details>")
	return template.HTML(b.String())
}

// precheckContinues reports whether the operator confirmed with warnings, so
// the selection history opens by default and the reminder is not hidden.
func precheckContinues(raw json.RawMessage) bool {
	var h struct {
		Decision string `json:"decision"`
	}
	return json.Unmarshal(raw, &h) == nil && h.Decision == "continueWithWarnings"
}

func regularFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

var report = template.Must(template.New("report").Funcs(template.FuncMap{
	"label": func(k string) string { return labels[k] },
	"sides": func() []string { return sides },
	"percent": func(p *float64) string {
		if p == nil {
			return "未知"
		}
		if *p < 1 && *p > 0.99995 {
			return "接近 100%"
		}
		return fmt.Sprintf("%.2f%%", *p*100)
	},
	"pretty": func(v json.RawMessage) string {
		var b bytes.Buffer
		_ = json.Indent(&b, v, "", "  ")
		return b.String()
	},
	"captureSummary":    captureSummary,
	"precheckContinues": precheckContinues,
}).Parse(reportHTML))

func render(ctx context.Context, r *Result) error {
	// Presentation flags are derived from the actual run directory so links
	// point only at files that really exist, and from the rows themselves.
	r.HasPairings = regularFile(filepath.Join(r.Dir, "pairings.json"))
	r.HasMatching = regularFile(filepath.Join(r.Dir, "matching.html"))
	seen := false
	for _, row := range r.Regions {
		if row.Single == nil {
			continue
		}
		r.HasSingle = true
		if !seen {
			row.FirstSingle = true
			seen = true
		}
	}
	var out bytes.Buffer
	if err := report.Execute(&out, r); err != nil {
		return err
	}
	info, err := commitFile(ctx, filepath.Join(r.Dir, "report.html"), out.Bytes())
	if err == nil && r.ReportIdentity != nil {
		r.ReportIdentity.file = info
		r.ReportIdentity.digest = sha256.Sum256(out.Bytes())
	}
	return err
}
