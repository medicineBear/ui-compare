package comparison

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
)

func load(dir string, r *Result) (map[string]*snapshot, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errors.New("无法读取任务目录")
	}
	defer root.Close()
	snaps := map[string]*snapshot{}
	for _, side := range sides {
		s := &snapshot{}
		if _, err := record(root, filepath.Join(side, "snapshot.json"), false, s); err != nil {
			return nil, err
		}
		if err := s.validate(side); err != nil {
			return nil, err
		}
		snaps[side] = s
		for _, msg := range s.Errors {
			r.Errors = append(r.Errors, side+" "+msg)
		}
		r.Inventory[side] = s.Inventory
		r.SkippedFrames[side] = s.Skipped
		if s.ValueMasks != nil {
			r.ValueMasks[side] = s.ValueMasks
		}
	}
	a, b := snaps["before"], snaps["after"]
	if a.Scenario != b.Scenario || !reflect.DeepEqual(a.Env, b.Env) || a.IgnoreTime != b.IgnoreTime {
		return nil, errors.New("两侧快照的场景、显示环境或时间处理方式不一致")
	}
	r.Scenario, r.Environment, r.IgnoreTime = a.Scenario, a.Env, a.IgnoreTime
	if _, err := record(root, "precheck.json", true, &r.Precheck); err != nil {
		return nil, err
	}
	var mapping struct {
		Pairs map[string]string `json:"pairs"`
	}
	data, err := record(root, "pairings.json", true, &mapping)
	if err != nil {
		return nil, err
	}
	if data != nil {
		if mapping.Pairs == nil {
			return nil, errors.New("缺少人工配对记录")
		}
		if err := applyPairs(snaps, mapping.Pairs); err != nil {
			return nil, err
		}
		r.ManualPairs = mapping.Pairs
	}
	return snaps, nil
}

// Only the in-memory index changes. Removing a candidate as it is used
// enforces one-to-one matching even if a second pair names the same target.
func applyPairs(snaps map[string]*snapshot, pairs map[string]string) error {
	for left, right := range pairs {
		next := "Manual-" + left + "-" + right
		for _, side := range sides {
			s := snaps[side]
			code := left
			if side == "after" {
				code = right
			}
			key := "Single-" + side + "-" + code
			entry := s.Regions[key]
			if entry == nil || entry.Single == nil || len(entry.Tiles) == 0 || s.Regions[next] != nil {
				return errors.New("人工配对无效，请检查两侧截图、编号和一对一关系")
			}
			if entry.FixedIncluded == nil {
				entry.FixedIncluded = new(true)
			}
			entry.Single = nil
			s.Regions[next] = entry
			delete(s.Regions, key)
			for i, v := range s.Planned {
				if v == key {
					s.Planned[i] = next
				}
			}
		}
	}
	return nil
}

func compareRegion(ctx context.Context, dir string, i int, key string, snaps map[string]*snapshot, threshold int) (*Row, error) {
	row := &Row{Key: key, Issues: []string{}, Sides: map[string]*Evidence{}, Boxes: [][4]int{}}
	prefix := fmt.Sprintf("diff/%d", i)
	arrays := map[string]*canvas{}
	a, b := snaps["before"].Regions[key], snaps["after"].Regions[key]
	for _, side := range sides {
		e := snaps[side].Regions[key]
		if e == nil {
			continue
		}
		if e.Single != nil {
			if a != nil && b != nil {
				return nil, errors.New("单侧区域与配对区域编号冲突")
			}
			row.Single = e.Single
		}
		c, err := assemble(ctx, filepath.Join(dir, side), e)
		if err != nil {
			return nil, err
		}
		arrays[side] = c
		info := c.info
		info.Image = prefix + "-" + side + ".png"
		row.Sides[side] = info
		if err := writePNG(ctx, filepath.Join(dir, info.Image), c.image); err != nil {
			return nil, err
		}
		for _, reason := range e.Issues {
			row.Issues = append(row.Issues, side+" "+reason)
		}
		if info.Fixed != nil && !info.Fixed.Included {
			row.Issues = append(row.Issues, side+" 旧快照未包含固定区域")
		}
		if e.Unknown || info.Covered < info.Total || info.Conflicts > 0 {
			row.Issues = append(row.Issues, side+" 范围未知、存在缺块或重叠像素不稳定")
		}
	}
	if a == nil || b == nil {
		if row.Single == nil {
			row.Issues = append(row.Issues, "未匹配或未采集到两侧证据")
		}
		return row, nil
	}
	row.Layout = !slices.Equal(row.Sides["before"].Size, row.Sides["after"].Size) ||
		!slices.Equal(a.Bounds, b.Bounds) || !slices.Equal(a.Insets, b.Insets)
	return row, comparePixels(ctx, row, arrays["before"], arrays["after"], threshold, prefix, dir)
}

func compare(ctx context.Context, r *Result, update func(string, int) error) error {
	snaps, err := load(r.Dir, r)
	if err != nil {
		return err
	}
	keys := map[string]bool{}
	for _, s := range snaps {
		for k := range s.Regions {
			keys[k] = true
		}
	}
	if len(keys) == 0 {
		r.Errors = append(r.Errors, "无可用区域")
	}
	found, review, partial := false, false, false
	for i, k := range slices.Sorted(maps.Keys(keys)) {
		if err := update(fmt.Sprintf("对比区域 %d / %d", i+1, len(keys)), 40+55*i/len(keys)); err != nil {
			return err
		}
		row, err := compareRegion(ctx, r.Dir, i, k, snaps, r.Threshold)
		if err != nil {
			return err
		}
		r.Regions = append(r.Regions, row)
		partial = partial || len(row.Issues) > 0
		if row.Single != nil {
			review = true
			r.SingleCounts[row.Single.Category]++
		}
		if row.Layout || (row.Changed != nil && *row.Changed > 0) {
			found = true
		}
	}
	for _, side := range sides {
		s := snaps[side]
		if s.Planned == nil {
			continue
		}
		planned := map[string]bool{}
		for _, key := range s.Planned {
			planned[key] = true
		}
		count := ProgressCount{Planned: len(planned)}
		for _, row := range r.Regions {
			info := row.Sides[side]
			if planned[row.Key] && info != nil && info.Coverage != nil && *info.Coverage == 1 && info.Conflicts == 0 && len(s.Regions[row.Key].Issues) == 0 {
				count.Full++
			}
		}
		if count.Full < count.Planned {
			r.Errors = append(r.Errors, side+" 计划滚动区域未全部覆盖")
		}
		r.ScrollCoverage[side] = count
	}
	r.Status = "complete"
	if partial || len(r.Errors) > 0 {
		r.Status = "partial"
	}
	r.ComparisonStatus = r.Status
	if review {
		r.ComparisonStatus = "review"
	}
	if found {
		r.Verdict = "changed"
	} else if r.ComparisonStatus == "complete" {
		r.Verdict = "no_change"
	}
	return nil
}
