package capture

import (
	"errors"
	"strconv"
)

type pendingFile struct {
	Side, ID, Category, Reason, Key string
	Target                          *configTarget
}

var (
	errConfigCandidates = errors.New("候选编号、所属侧或分类无效，请检查 regions 和 pending")
	errBindings         = errors.New("bindings 必须引用不同的待确认候选编号")
)

func candidateIndex(id string) (int, bool) {
	if len(id) < 4 || id[0] != 'R' {
		return 0, false
	}
	number, err := strconv.Atoi(id[1:])
	if err != nil || number < 1 || CandidateID(number-1) != id {
		return 0, false
	}
	return number - 1, true
}

// Only fixed diagnostics can reach snapshots. Legacy discovery files omitted
// category and only the original ambiguity reason opted into single capture.
func (item pendingFile) metadata() (Pending, error) {
	index, ok := candidateIndex(item.ID)
	if !ok || item.Side != "before" && item.Side != "after" {
		return Pending{}, errConfigCandidates
	}
	key := "Single-" + item.Side + "-" + item.ID
	if item.Key != "" && item.Key != key {
		return Pending{}, errConfigCandidates
	}
	if item.Category == "" {
		item.Category = "skipped"
		if item.Reason == "缺少唯一对应区域" {
			item.Category = "ambiguous"
		}
	}
	p := Pending{Index: index, Key: key, Side: item.Side, ID: item.ID, Category: item.Category}
	switch {
	case item.Category == "skipped":
		switch item.Reason {
		case "当前不可见", "定位失败", "定位不唯一", "定位失败或不唯一":
			p.Reason = item.Reason
		default:
			p.Reason = "发现时未能确认区域"
		}
	case item.Category == "ambiguous":
		p.Reason = "缺少唯一对应区域"
	case item.Category == "added" && item.Side == "after", item.Category == "removed" && item.Side == "before":
		p.Reason = "另一侧未找到对应区域"
	default:
		return Pending{}, errConfigCandidates
	}
	return p, nil
}

func (item pendingFile) resolve() (ConfigPending, error) {
	meta, err := item.metadata()
	if err != nil {
		return ConfigPending{}, err
	}
	p := ConfigPending{Pending: meta}
	if item.Target == nil && p.Category == "skipped" {
		return p, nil
	}
	if item.Target == nil {
		return ConfigPending{}, errConfigSelector
	}
	target, err := item.Target.apply(Target{})
	if err != nil {
		return ConfigPending{}, err
	}
	if target.Selector == "" {
		return ConfigPending{}, errConfigSelector
	}
	p.Target = target
	return p, nil
}

// Never promote a file-supplied message (which can contain URLs) to evidence.
func discoveryWarnings(count int) []string {
	warnings := make([]string, count)
	for i := range warnings {
		warnings[i] = "发现时存在框架异常，请重新检查框架和授权来源"
	}
	return warnings
}

func (c *Config) bindCandidates(raw configFile) error {
	// Keep nil distinct from a successful discovery with no warnings.
	if raw.DiscoveryIssues != nil {
		c.DiscoveryIssues = discoveryWarnings(len(raw.DiscoveryIssues))
	}
	type ref struct{ side, id string }
	used := map[ref]bool{}
	for _, rule := range c.Regions {
		if rule.Candidates == [2]string{} {
			continue
		}
		for i, side := range [...]string{"before", "after"} {
			r := ref{side, rule.Candidates[i]}
			if _, ok := candidateIndex(r.id); !ok || used[r] {
				return errConfigCandidates
			}
			used[r] = true
		}
	}
	pending := make([]ConfigPending, len(raw.Pending))
	free := make(map[ref]Target, len(pending))
	for i, item := range raw.Pending {
		r := ref{item.Side, item.ID}
		if used[r] {
			return errConfigCandidates
		}
		used[r] = true
		p, err := item.resolve()
		if err != nil {
			return err
		}
		pending[i] = p
		free[r] = p.Target
	}

	// Iterate in original candidate order and consume both sides exactly once.
	bound := 0
	for _, p := range pending {
		id, ok := raw.Bindings[p.ID]
		if p.Side != "before" || !ok {
			continue
		}
		left, right := ref{"before", p.ID}, ref{"after", id}
		if free[left].Selector == "" || free[right].Selector == "" {
			return errBindings
		}
		c.Regions = append(c.Regions, Rule{Key: "Manual-" + p.ID, Before: free[left], After: free[right],
			Match: "手动配对", Candidates: [2]string{p.ID, id}})
		delete(free, left)
		delete(free, right)
		bound++
	}
	if bound != len(raw.Bindings) {
		return errBindings
	}
	keys := map[string]bool{"初始视口": true, "弹窗视口": true}
	for _, rule := range c.Regions {
		if !validConfigName(rule.Key) || keys[rule.Key] {
			return errConfigKey
		}
		keys[rule.Key] = true
	}
	c.Pending = make([]ConfigPending, 0, len(free))
	for _, p := range pending {
		if _, ok := free[ref{p.Side, p.ID}]; !ok {
			continue
		}
		if p.Category != "skipped" && keys[p.Key] {
			return errConfigKey
		}
		c.Pending = append(c.Pending, p)
	}
	// Automatic discovery replaces both lists. A hand-edited discovery
	// file must explicitly keep regions (even []) to use its remaining data.
	if c.Regions == nil && (len(c.Pending) > 0 || len(c.DiscoveryIssues) > 0) {
		return errors.New("保留待确认项或发现异常时请填写 regions，无已配对区域可填 []")
	}
	return nil
}
