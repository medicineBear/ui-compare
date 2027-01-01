package fixtures

import (
	"bytes"
	"encoding/json"
	"errors"
	"html/template"
	"maps"
	"slices"

	"ui-compare/internal/capture"
)

// Match contains only synthetic oracle names and matcher-generated labels.
type Match struct {
	Before string `json:"before"`
	After  string `json:"after"`
	Match  string `json:"match"`
	Key    string `json:"key"`
}

// Score measures object identity. Pixel coverage and visual differences are
// reported separately by the comparison engine.
type Score struct {
	Passed     bool                         `json:"passed"`
	Expected   int                          `json:"expected"`
	Correct    []Match                      `json:"correct"`
	Wrong      []Match                      `json:"wrong"`
	Missed     []string                     `json:"missed"`
	Pending    map[string][]string          `json:"pending"`
	Issues     []string                     `json:"issues"`
	Dialog     bool                         `json:"dialog"`
	Candidates map[string]map[string]string `json:"candidates"`
	Names      map[string]string            `json:"names"`
}

// Grade runs after Match. truth holds each candidate's data-oracle value in
// original side-local order. Unknown page content must never reach the report.
func Grade(pairs []capture.MatchPair, pending []capture.Pending, truth [2][]string, dialog bool) Score {
	expected := []string{"east", "events", "invoice", "paid", "returns", "timeline", "west"}
	review := [2][]string{{"a", "b", "removed"}, {"a", "b", "added"}}
	if dialog {
		expected, review = []string{"detail", "east"}, [2][]string{}
	}
	s := Score{
		Dialog: dialog, Expected: len(expected), Names: maps.Clone(names),
		Correct: []Match{}, Wrong: []Match{}, Missed: []string{}, Issues: []string{},
		Pending:    map[string][]string{"before": {}, "after": {}},
		Candidates: map[string]map[string]string{"before": {}, "after": {}},
	}
	for i, side := range sides {
		inventory := []string{}
		for j, name := range truth[i] {
			if _, ok := names[name]; !ok {
				name = "unexpected"
			}
			s.Candidates[side][capture.CandidateID(j)] = name
			inventory = append(inventory, name)
		}
		want := slices.Concat(expected, review[i])
		slices.Sort(inventory)
		slices.Sort(want)
		if !slices.Equal(inventory, want) {
			s.Issues = append(s.Issues, side+" 候选区域缺失、重复或超出预期")
		}
	}
	lookup := func(side string, index int) string {
		name := s.Candidates[side][capture.CandidateID(index)]
		if name == "" {
			return "unexpected"
		}
		return name
	}
	found := map[string]bool{}
	for _, pair := range pairs {
		item := Match{Before: lookup("before", pair.Before), After: lookup("after", pair.After)}
		ids := [2]string{capture.CandidateID(pair.Before), capture.CandidateID(pair.After)}
		item.Key = "Auto-" + ids[0]
		switch pair.Match {
		case "业务键", "区域标签", "框架上下文", "唯一滚动类型":
			item.Match = pair.Match
		default:
			item.Match = "未知依据"
		}
		if pair.Key == item.Key && pair.Candidates == ids && item.Match == pair.Match &&
			item.Before == item.After && slices.Contains(expected, item.Before) && !found[item.Before] {
			found[item.Before] = true
			s.Correct = append(s.Correct, item)
		} else {
			s.Wrong = append(s.Wrong, item)
		}
	}
	for _, name := range expected {
		if !found[name] {
			s.Missed = append(s.Missed, name)
		}
	}
	for _, p := range pending {
		if !slices.Contains(sides[:], p.Side) {
			s.Issues = append(s.Issues, "待确认区域来源无效")
			continue
		}
		name := lookup(p.Side, p.Index)
		s.Pending[p.Side] = append(s.Pending[p.Side], name)
		category := "ambiguous"
		if name == "removed" || name == "added" {
			category = name
		}
		if p.ID != capture.CandidateID(p.Index) || p.Key != "Single-"+p.Side+"-"+p.ID || p.Category != category {
			s.Issues = append(s.Issues, p.Side+" 待确认区域编号或分类异常")
		}
	}
	for i, side := range sides {
		group := slices.Clone(s.Pending[side])
		slices.Sort(group)
		slices.Sort(review[i])
		if !slices.Equal(group, review[i]) {
			s.Issues = append(s.Issues, side+" 待确认区域缺失、重复或超出预期")
		}
	}
	s.Passed = len(s.Wrong) == 0 && len(s.Missed) == 0 && len(s.Issues) == 0
	return s
}

// Label is used by the standalone report to cross-reference inventory IDs.
func (s Score) Label(side, key string) string {
	for id, value := range s.Candidates[side] {
		if value == key && s.Names[key] != "" {
			return id + "　" + s.Names[key]
		}
	}
	return "未知区域"
}

func SaveScore(dir string, score Score) error {
	data, err := json.MarshalIndent(score, "", "  ")
	var page bytes.Buffer
	if err != nil || scorePage.Execute(&page, score) != nil {
		return errors.New("无法生成订单配对验收报告")
	}
	return writePair(dir, [2]string{"matching.json", "matching.html"}, [2]string{string(data) + "\n", page.String()})
}

var scorePage = template.Must(template.New("score").Parse(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>订单工作台 · 区域配对验收</title>
<style>
*{box-sizing:border-box}body{margin:0;background:#edf2f6;color:#162d43;font:15px/1.6 system-ui,"Microsoft YaHei",sans-serif}
main{max-width:980px;margin:32px auto;padding:0 16px}header,section{margin-bottom:18px;background:white;border-radius:12px;padding:24px;overflow:auto}
header{background:#102d43;color:white}h1,h2,p{margin:6px 0}h1{font-size:25px}h2{font-size:18px}small{color:#c2d5e2}
table{border-collapse:collapse;width:100%;white-space:nowrap}td,th{padding:10px;text-align:left;border-bottom:1px solid #dae3ec}
b{color:#007363}.warn{color:#a82138}
</style></head><body><main>
<header><small>UI COMPARE　/　订单处理中心{{if .Dialog}}　/　订单详情{{end}}</small>
<h1>区域配对验收　{{if .Passed}}通过{{else}}需复核{{end}}</h1>
<p>正确 {{len .Correct}} / {{.Expected}}　误配 {{len .Wrong}}　漏配 {{len .Missed}}</p>
<small>本页只检验合成数据的对象对应关系。覆盖范围和视觉变化见差异报告。</small></header>
<section><h2>自动配对</h2>
<table><thead><tr><th>旧版</th><th>新版</th><th>匹配依据</th><th>判定</th></tr></thead><tbody>
{{range .Wrong}}<tr><td>{{$.Label "before" .Before}}</td><td>{{$.Label "after" .After}}</td><td>{{.Match}}</td><td class="warn">误配</td></tr>{{end}}
{{range .Correct}}<tr><td>{{$.Label "before" .Before}}</td><td>{{$.Label "after" .After}}</td><td>{{.Match}}</td><td><b>正确</b></td></tr>{{end}}
</tbody></table>
{{range .Missed}}<p class="warn">漏配 {{index $.Names .}}</p>{{end}}</section>
<section><h2>待确认区域</h2>
{{if .Dialog}}<p>弹窗只包含正文与华东仓表格，预期没有待确认区域。</p>{{else}}
<p>两张同名复核表无法唯一定位，旧版预留单和新版调拨单没有对应区域。预期每侧各保留三项。</p>{{end}}
<p><b>旧版</b>{{range .Pending.before}}　{{$.Label "before" .}}{{else}}　无{{end}}</p>
<p><b>新版</b>{{range .Pending.after}}　{{$.Label "after" .}}{{else}}　无{{end}}</p>
{{range .Issues}}<p class="warn">{{.}}</p>{{end}}</section>
</main></body></html>
`))
