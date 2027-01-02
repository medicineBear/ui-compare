package comparison

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"path/filepath"
)

//go:embed report.html
var reportHTML string

var labels = map[string]string{
	"complete": "完整", "partial": "部分完成", "review": "有单侧区域待复核", "unknown": "结论待定",
	"changed": "发现差异", "no_change": "可比范围内未发现差异", "failed": "失败", "cancelled": "已取消",
	"before": "旧版", "after": "新版", "ambiguous": "配对歧义", "removed": "疑似删除", "added": "疑似新增",
	"off": "关闭", "time": "忽略时间", "seconds": "忽略秒数",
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
}).Parse(reportHTML))

func render(ctx context.Context, r *Result) error {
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
