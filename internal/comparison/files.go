package comparison

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const maxJSONBytes = 16 << 20
const maxPNGBytes = 64 << 20

var errWrite = errors.New("无法保存任务，请检查输出目录权限和磁盘空间")
var errPNG = errors.New("PNG 缺失、损坏或超出单区 1200 万像素限制")

// RunFolder is optional. Only the desktop's default Reports parent can be
// created on demand. A disappeared explicit choice must never be recreated.
type RunFolder struct {
	Name         string
	CreateParent bool
	Location     *OutputLocation
}

// Apply Windows device and component rules on every desktop platform.
func (f RunFolder) Validate() error {
	name := f.Name
	base, _, _ := strings.Cut(name, ".")
	base = strings.ToUpper(strings.TrimRight(base, " "))
	invalid := errors.New("请填写单个目录名，避免系统保留名、非法字符、末尾空格或句点")
	if !utf8.ValidString(name) || strings.TrimSpace(name) == "" || strings.HasSuffix(name, ".") ||
		strings.HasSuffix(name, " ") || strings.ContainsAny(name, "/\\:*?\"<>|") ||
		strings.IndexFunc(name, func(r rune) bool { return r < 32 }) >= 0 {
		return invalid
	}
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return invalid
	}
	if (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) &&
		utf8.RuneCountInString(base) == 4 && strings.Contains("123456789¹²³", base[3:]) {
		return invalid
	}
	return nil
}

func (f RunFolder) create(base string) (*runOutput, error) {
	if err := f.Validate(); err != nil {
		return nil, err
	}
	if f.Location == nil {
		var err error
		f.Location, err = SelectOutput(base, f.CreateParent)
		if err != nil {
			return nil, err
		}
	}
	parent, err := f.Location.open(base, true)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	dir := filepath.Join(base, f.Name)
	if err := parent.Mkdir(f.Name, 0700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, errors.New("同名文件或目录已存在，请更换目录名。已有报告未被覆盖")
		}
		return nil, errWrite
	}
	root, err := parent.OpenRoot(f.Name)
	if err != nil {
		return nil, errLocation
	}
	info, err := rootInfo(root)
	report := &ReportIdentity{location: f.Location, dir: dir, task: info}
	if err != nil || report.checkDir() != nil {
		root.Close()
		return nil, errLocation
	}
	return &runOutput{dir: dir, root: root, report: report}, nil
}

// Resolve existing ancestors before creating anything, even when output is
// reached via a directory alias or does not yet exist.
func newRun(o Options) (*runOutput, error) {
	base, err := filepath.Abs(o.Output)
	if err != nil || o.Output == "" {
		return nil, errWrite
	}
	if o.Mode == "replay" {
		src, err := os.Lstat(filepath.Clean(o.Source))
		if err != nil || !src.IsDir() || o.Source == "" {
			return nil, errors.New("请选择原任务目录，不接受目录链接")
		}
		parent := base
		for {
			p, err := filepath.EvalSymlinks(parent)
			if err == nil {
				parent = p
				break
			}
			if !errors.Is(err, os.ErrNotExist) || filepath.Dir(parent) == parent {
				return nil, errWrite
			}
			parent = filepath.Dir(parent)
		}
		for {
			dir, err := os.Stat(parent)
			if err != nil {
				return nil, errWrite
			}
			if os.SameFile(src, dir) {
				return nil, errors.New("请在原任务目录之外保存重放结果")
			}
			if filepath.Dir(parent) == parent {
				break
			}
			parent = filepath.Dir(parent)
		}
	}
	if o.Folder != nil {
		return o.Folder.create(base)
	}
	if os.MkdirAll(base, 0700) != nil {
		return nil, errWrite
	}
	dir, err := os.MkdirTemp(base, "UICompare-")
	if err != nil {
		return nil, errWrite
	}
	return &runOutput{dir: dir}, nil
}

func writeFile(ctx context.Context, path string, data []byte) error {
	_, err := commitFile(ctx, path, data)
	return err
}

func commitFile(ctx context.Context, path string, data []byte) (os.FileInfo, error) {
	root, err := OutputRoot(ctx, filepath.Dir(path))
	if err != nil {
		return nil, errLocation
	}
	defer root.Close()
	name := filepath.Base(path)
	tmp := name + ".tmp"
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return nil, errWrite
	}
	_, err = f.Write(data)
	info, statErr := f.Stat()
	if f.Close() != nil || err != nil || statErr != nil || root.Rename(tmp, name) != nil {
		_ = root.Remove(tmp)
		return nil, errWrite
	}
	return info, nil
}

func saveJSON(path string, v any) error {
	return writeJSON(context.Background(), path, v)
}

func writeJSON(ctx context.Context, path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return errWrite
	}
	return writeFile(ctx, path, data)
}

func savePNG(path string, im image.Image) error {
	return writePNG(context.Background(), path, im)
}

func writePNG(ctx context.Context, path string, im image.Image) error {
	root, err := OutputRoot(ctx, filepath.Dir(path))
	if err != nil {
		return errLocation
	}
	defer root.Close()
	name := filepath.Base(path)
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errWrite
	}
	err = png.Encode(f, im)
	if f.Close() != nil || err != nil {
		_ = root.Remove(name)
		return errWrite
	}
	return nil
}

func pngBytes(r io.Reader) ([]byte, image.Config, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxPNGBytes+1))
	if err != nil || len(data) > maxPNGBytes {
		return nil, image.Config{}, errPNG
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || !validSize(cfg.Width, cfg.Height) {
		return nil, image.Config{}, errPNG
	}
	return data, cfg, nil
}

func readPNG(path string) (*image.RGBA, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errPNG
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errPNG
	}
	defer f.Close()
	return decodePNG(f)
}

func decodePNG(r io.Reader) (*image.RGBA, error) {
	data, _, err := pngBytes(r)
	if err != nil {
		return nil, err
	}
	im, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errPNG
	}
	if rgb, ok := im.(*image.RGBA); ok && rgb.Opaque() {
		return rgb, nil
	}
	// Use the visible result on white. Never expose RGB hidden by transparency.
	out := image.NewRGBA(im.Bounds())
	draw.Draw(out, out.Rect, image.White, image.Point{}, draw.Src)
	draw.Draw(out, out.Rect, im, image.Point{}, draw.Over)
	return out, nil
}

func record(root *os.Root, name string, optional bool, target any) ([]byte, error) {
	bad := errors.New(name + " 缺失、格式错误或为链接")
	stat, err := root.Lstat(name)
	if optional && errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > maxJSONBytes {
		return nil, bad
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, bad
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxJSONBytes+1))
	if err != nil || len(b) > maxJSONBytes || json.Unmarshal(b, target) != nil {
		return nil, bad
	}
	return b, nil
}

func openTile(folder *os.Root, name string) (*os.File, error) {
	if !tileName(name) {
		return nil, errors.New("分块路径无效")
	}
	info, err := folder.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("分块缺失或为链接")
	}
	file, err := folder.Open(name)
	if err != nil {
		return nil, errPNG
	}
	return file, nil
}

func copyTile(ctx context.Context, folder *os.Root, dir string, t tile, e *region) error {
	file, err := openTile(folder, t.File)
	if err != nil {
		return err
	}
	defer file.Close()
	data, cfg, err := pngBytes(file)
	if err != nil {
		return err
	}
	if t.X < 0 || t.Y < 0 || t.X > e.Size[0]-cfg.Width || t.Y > e.Size[1]-cfg.Height {
		return errors.New("分块坐标超出画布")
	}
	return writeFile(ctx, filepath.Join(dir, t.File), data)
}

// Copy only v1 records and the tiles they reference. Never copy arbitrary
// sibling files, old reports, discovery data, or unselected capture attempts.
func replay(ctx context.Context, source, dir string) error {
	root, err := os.OpenRoot(filepath.Clean(source))
	if err != nil {
		return errors.New("无法打开原任务目录")
	}
	defer root.Close()
	for _, name := range []string{"precheck.json", "pairings.json"} {
		var raw json.RawMessage
		b, err := record(root, name, true, &raw)
		if err != nil {
			return err
		}
		if b != nil {
			if err := writeFile(ctx, filepath.Join(dir, name), b); err != nil {
				return err
			}
		}
	}
	for _, side := range sides {
		stat, err := root.Lstat(side)
		if err != nil || !stat.IsDir() {
			return errors.New("缺少快照目录或目录为链接")
		}
		folder, err := root.OpenRoot(side)
		if err != nil {
			return errors.New("无法打开快照目录")
		}
		defer folder.Close()
		var snap snapshot
		b, err := record(folder, "snapshot.json", false, &snap)
		if err != nil {
			return err
		}
		if err := snap.validate(side); err != nil {
			return err
		}
		out := filepath.Join(dir, side)
		for _, e := range snap.Regions {
			for _, t := range e.Tiles {
				if err := ctx.Err(); err != nil {
					return err
				}
				if err := copyTile(ctx, folder, out, t, e); err != nil {
					return err
				}
			}
		}
		if err := writeFile(ctx, filepath.Join(out, "snapshot.json"), b); err != nil {
			return err
		}
	}
	return nil
}

func (s *snapshot) validate(side string) error {
	if s.Version != 1 || s.Side != side || s.Scenario == "" || s.Regions == nil {
		return errors.New("快照版本、方向、场景或区域清单无效")
	}
	for k, e := range s.Regions {
		if e == nil || len(e.Size) != 2 || !validSize(e.Size[0], e.Size[1]) || e.Tiles == nil {
			return errors.New("区域尺寸或分块清单无效")
		}
		if len(e.Bounds) != 0 && len(e.Bounds) != 4 {
			return errors.New("区域边界格式错误")
		}
		if _, err := fixedAreas(e); err != nil {
			return err
		}
		if v := e.Single; v != nil {
			if v.Side != side || v.ID == "" || k != "Single-"+side+"-"+v.ID ||
				(v.Category != "added" && v.Category != "removed" && v.Category != "ambiguous") {
				return errors.New("单侧区域标识与快照不一致")
			}
		}
	}
	if s.IgnoreTime == "" {
		s.IgnoreTime = "off"
	}
	return nil
}

func generate(ctx context.Context, o Options, dir string) error {
	for i, side := range sides {
		if err := ctx.Err(); err != nil {
			return err
		}
		folder := filepath.Join(dir, side)
		snap := snapshot{Version: 1, Side: side, Errors: []string{}, Inventory: []any{}, Regions: map[string]*region{}}
		e := &region{Issues: []string{}, Tiles: []tile{}}
		if o.Mode == "images" {
			snap.Scenario = "手动导入，仅限已脱敏图片"
			snap.Regions["导入图片"] = e
			im, err := readPNG([]string{o.Before, o.After}[i])
			if err != nil {
				return err
			}
			e.Size = []int{im.Rect.Dx(), im.Rect.Dy()}
			if err := writePNG(ctx, filepath.Join(folder, "image.png"), im); err != nil {
				return err
			}
			e.Tiles = append(e.Tiles, tile{File: "image.png"})
		} else {
			snap.Scenario = "V0.2 固定表头模拟"
			snap.Regions["订单明细正文"] = e
			if err := demoTiles(ctx, folder, e, side == "after", o.Missing); err != nil {
				return err
			}
		}
		if err := writeJSON(ctx, filepath.Join(folder, "snapshot.json"), snap); err != nil {
			return err
		}
	}
	return nil
}

func axis(total, visible int) []int {
	var starts []int
	for p := 0; p < total-visible; p += max(1, visible*9/10) {
		starts = append(starts, p)
	}
	return append(starts, total-visible)
}

func demoTiles(ctx context.Context, dir string, e *region, after, missing bool) error {
	e.Size = []int{2400, 1800}
	im := image.NewRGBA(image.Rect(0, 0, 2400, 1800))
	paint := func(r image.Rectangle, c uint32) {
		draw.Draw(im, r, image.NewUniform(color.RGBA{byte(c >> 16), byte(c >> 8), byte(c), 255}), image.Point{}, draw.Src)
	}
	paint(im.Rect, 0xf7fafc)
	for x := 0; x < 2400; x += 160 {
		paint(image.Rect(x, 0, x+1, 1800), 0xbbcedb)
	}
	for y := 0; y < 1800; y += 50 {
		paint(image.Rect(0, y, 2400, y+1), 0xbbcedb)
	}
	fill := uint32(0x247666)
	if after {
		fill = 0xd84627
	}
	paint(image.Rect(100, 510, 140, 530), fill)
	for _, y := range axis(1800, 500) {
		for _, x := range axis(2400, 800) {
			if err := ctx.Err(); err != nil {
				return err
			}
			if missing && after && x == 720 && y == 450 {
				e.Issues = append(e.Issues, "模拟缺块 x=720, y=450")
				continue
			}
			t := tile{File: fmt.Sprintf("%02d.png", len(e.Tiles)), X: x, Y: y}
			if err := writePNG(ctx, filepath.Join(dir, t.File), im.SubImage(image.Rect(x, y, x+800, y+500))); err != nil {
				return err
			}
			e.Tiles = append(e.Tiles, t)
		}
	}
	return nil
}
