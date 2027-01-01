package comparison

import (
	"context"
	"crypto/sha256"
	"errors"
	"image"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
)

// PairSource is an immutable index into an existing redacted task. Only the
// catalog and prior mapping can be sent to the editor, never raw snapshot data.
type PairSource struct {
	Threshold int                   `json:"threshold"`
	Items     map[string][]PairItem `json:"items"`
	Original  map[string]string     `json:"original"`

	dir          string
	fingerprints [4][sha256.Size]byte
	regions      map[string]map[string]*region
}

type PairItem struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Size     [2]int `json:"size"`
}

func taskRoot(dir string) (*os.Root, error) {
	info, err := os.Lstat(filepath.Clean(dir))
	if dir != "" && err == nil && info.IsDir() {
		if root, err := os.OpenRoot(dir); err == nil {
			return root, nil
		}
	}
	return nil, errors.New("请选择已有任务目录，不接受目录链接")
}

func taskSide(root *os.Root, side string) (*os.Root, error) {
	info, err := root.Lstat(side)
	if err == nil && info.IsDir() {
		if folder, err := root.OpenRoot(side); err == nil {
			return folder, nil
		}
	}
	return nil, errors.New("缺少两侧快照目录或目录为链接")
}

// OpenPairSource intentionally ignores generated diff images: a manual pair
// may already have merged those images, while both v1 snapshots retain singles.
func OpenPairSource(dir string) (*PairSource, error) {
	root, err := taskRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var manifest struct {
		Threshold   *int
		ManualPairs map[string]string
	}
	data, err := record(root, "manifest.json", false, &manifest)
	if err != nil {
		return nil, err
	}
	if manifest.Threshold == nil || *manifest.Threshold < 0 || *manifest.Threshold > 255 {
		return nil, errors.New("原报告缺少有效的差异阈值")
	}
	p := &PairSource{
		dir: dir, Threshold: *manifest.Threshold, Original: manifest.ManualPairs,
		Items: map[string][]PairItem{}, regions: map[string]map[string]*region{},
	}
	p.fingerprints[0] = sha256.Sum256(data)
	var saved struct{ Pairs map[string]string }
	data, err = record(root, "pairings.json", true, &saved)
	if err != nil {
		return nil, err
	}
	if data != nil {
		if saved.Pairs == nil || p.Original != nil && !maps.Equal(saved.Pairs, p.Original) {
			return nil, errors.New("原报告与人工配对记录不一致")
		}
		p.Original = saved.Pairs
	}
	if p.Original == nil {
		p.Original = map[string]string{}
	}
	p.fingerprints[1] = sha256.Sum256(data)

	var before *snapshot
	for i, side := range sides {
		folder, err := taskSide(root, side)
		if err != nil {
			return nil, err
		}
		s := &snapshot{}
		data, err := record(folder, "snapshot.json", false, s)
		folder.Close()
		if err != nil {
			return nil, err
		}
		if err = s.validate(side); err != nil {
			return nil, err
		}
		if i == 0 {
			before = s
		} else if s.Scenario != before.Scenario || !reflect.DeepEqual(s.Env, before.Env) || s.IgnoreTime != before.IgnoreTime {
			return nil, errors.New("两侧快照的场景、显示环境或时间处理方式不一致")
		}
		p.fingerprints[i+2] = sha256.Sum256(data)
		p.regions[side] = s.Regions
		p.Items[side] = []PairItem{}
		for _, key := range slices.Sorted(maps.Keys(s.Regions)) {
			r := s.Regions[key]
			for _, part := range r.Tiles {
				if !tileName(part.File) {
					return nil, errors.New("分块路径无效")
				}
			}
			if r.Single == nil || len(r.Tiles) == 0 {
				continue
			}
			item := PairItem{ID: r.Single.ID, Category: r.Single.Category, Size: [2]int(r.Size)}
			if r.FixedIncluded != nil && !*r.FixedIncluded && len(r.Insets) == 4 {
				item.Size[0] += r.Insets[0] + r.Insets[2]
				item.Size[1] += r.Insets[1] + r.Insets[3]
			}
			p.Items[side] = append(p.Items[side], item)
		}
	}
	if err = p.Validate(p.Original); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *PairSource) entry(side, id string) *region {
	return p.regions[side]["Single-"+side+"-"+id]
}

// Validate runs before creating output and again through applyPairs on the
// copied snapshots. One-to-one applies to both endpoints, even on edits.
func (p *PairSource) Validate(pairs map[string]string) error {
	used, keys := map[string]bool{}, map[string]bool{}
	for left, right := range pairs {
		a, b := p.entry("before", left), p.entry("after", right)
		if a == nil || b == nil || a.Single == nil || b.Single == nil || len(a.Tiles) == 0 || len(b.Tiles) == 0 {
			return errors.New("只能配对已有截图的两侧单独区域")
		}
		if used[right] {
			return errors.New("同一截图只能配对一次")
		}
		key := "Manual-" + left + "-" + right
		if keys[key] || p.regions["before"][key] != nil || p.regions["after"][key] != nil {
			return errors.New("人工配对编号冲突")
		}
		used[right], keys[key] = true, true
	}
	return nil
}

// Preview reassembles the chosen region with exactly the same masks, rounded
// corners, missing pixels and overlap handling as the report. The browser does
// not supply a file name and no temporary images are written.
func (p *PairSource) Preview(ctx context.Context, side string, index int) (image.Image, bool, error) {
	items := p.Items[side]
	if index < 0 || index >= len(items) {
		return nil, false, errors.New("无效的预览区域")
	}
	root, err := taskRoot(p.dir)
	if err != nil {
		return nil, false, err
	}
	defer root.Close()
	folder, err := taskSide(root, side)
	if err != nil {
		return nil, false, err
	}
	defer folder.Close()
	data, err := record(folder, "snapshot.json", false, new(snapshot))
	if err != nil || sha256.Sum256(data) != p.fingerprints[2+slices.Index(sides, side)] {
		return nil, false, errors.New("快照已变化，请重新选择原任务目录")
	}
	entry := p.entry(side, items[index].ID)
	c, err := assembleWith(ctx, entry, func(name string) (*image.RGBA, error) {
		file, err := openTile(folder, name)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		return decodePNG(file)
	})
	if err != nil {
		return nil, false, err
	}
	partial := len(entry.Issues) > 0 || entry.Unknown || c.info.Covered < c.info.Total || c.info.Conflicts > 0
	return c.image, partial, nil
}

// ReplayOptions distinguishes an explicit empty mapping (undo all pairs) from
// a nil mapping (ordinary replay). The original directory stays read-only.
func (p *PairSource) ReplayOptions(output string, pairs map[string]string) (Options, error) {
	if pairs == nil || maps.Equal(p.Original, pairs) {
		return Options{}, errors.New("请先添加或解除配对")
	}
	if err := p.Validate(pairs); err != nil {
		return Options{}, err
	}
	fresh, err := OpenPairSource(p.dir)
	if err != nil || p.fingerprints != fresh.fingerprints {
		return Options{}, errors.New("原任务已变化，请重新选择原任务目录")
	}
	return Options{Mode: "replay", Source: p.dir, Output: output, Threshold: p.Threshold, Pairs: maps.Clone(pairs)}, nil
}
