package capture

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"iter"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"ui-compare/internal/comparison"
)

// ErrUnstable is the only recoverable error from Shot. In particular, a
// redaction failure or a changed document must stop the scan immediately.
var ErrUnstable = errors.New("图像或边界未稳定")

type TilePlan struct {
	Insets   [4]int // left, top, right, bottom
	Virtual  bool
	Single   *comparison.Single
	MaxTiles int  // per round, 0 means 100
	Budget   *int // optional shared limit across regions and attempts
}

// TileSource operations are serialized. Scroll waits for the element to settle.
// Shot must only return a verified, redacted CSS-pixel viewport. The caller
// guards document identity, prepares masks and restores the page on exit.
type TileSource struct {
	Scroll    func(context.Context, int, int) error
	Measure   func(context.Context) (Geometry, error)
	Shot      func(context.Context, Geometry) (*image.NRGBA, error)
	OnTile    func(round, index int)                // optional, both indices are one-based
	OnAttempt func(*comparison.CaptureRegion) error // optional, read-only best round so far
}

// Geometry fields that must not change as a result of scrolling.
type shape struct {
	Size   [2]int     `json:"size"`
	Bounds [4]int     `json:"bounds"`
	Window [2]int     `json:"window"`
	Clip   [4]int     `json:"clip"`
	Gutter [2]float64 `json:"gutter"`
}

func (g Geometry) shape() shape {
	return shape{g.Size, g.Bounds, g.Window, g.Clip, g.Gutter}
}

type attempt struct {
	Number    int         `json:"number"`
	Before    shape       `json:"before"`
	After     shape       `json:"after"`
	Tiles     int         `json:"tiles"`
	Covered   int         `json:"coveredPixels"`
	Conflicts int         `json:"conflicts"`
	Reason    string      `json:"reason"`
	Position  *[2]int     `json:"position,omitempty"`
	Scroll    *[2]float64 `json:"scroll,omitempty"`
}

const (
	complete = "完成"
	clipped  = "父级裁剪"
	limited  = "达到分块上限"
	drift    = "滚动期间内容尺寸或容器边界变化"
)

func (a attempt) betterThan(old attempt) bool {
	// Both areas are bounded by 12M pixels, so cross multiplication fits int64.
	if (a.Reason == complete) != (old.Reason == complete) {
		return a.Reason == complete
	}
	if (a.Before == a.After) != (old.Before == old.After) {
		return a.Before == a.After
	}
	area := func(v attempt) int64 { return int64(v.Before.Size[0]) * int64(v.Before.Size[1]) }
	if left, right := int64(a.Covered)*area(old), int64(old.Covered)*area(a); left != right {
		return left > right
	}
	if a.Conflicts != old.Conflicts {
		return a.Conflicts < old.Conflicts
	}
	return a.Number > old.Number
}

func (g Geometry) empty() bool {
	return g.Clip[0] >= g.Clip[2] || g.Clip[1] >= g.Clip[3]
}

// Use the visible body as the stride, but keep the real client dimensions
// when computing the maximum scroll. Never subtract a clipped header twice.
func (g Geometry) stride(insets [4]int) ([2]int, error) {
	var step [2]int
	if g.Size[0] <= 0 || g.Size[1] <= 0 || g.Size[0] > 12_000_000/g.Size[1] {
		return step, errors.New("区域尺寸无效或超过单区 1200 万像素上限")
	}
	for axis, window := range g.Window {
		start := g.Bounds[axis]
		if window <= 0 || window > g.Size[axis] || window != g.Bounds[axis+2] ||
			g.Clip[axis] < 0 || g.Clip[axis] < start || g.Clip[axis+2] > start+window {
			return step, errGeometry
		}
		first, last := insets[axis], insets[axis+2]
		if first < 0 || last < 0 || last >= window || first >= window-last {
			return step, errors.New("固定边界无效或覆盖整个滚动视口")
		}
		body := min(g.Clip[axis+2], start+window-last) - max(g.Clip[axis], start+first)
		if body <= 0 {
			return step, errors.New("固定区遮住了全部可见内容")
		}
		step[axis] = max(1, body*9/10)
	}
	return step, nil
}

// Generate positions lazily. A one-pixel stride on a long page should still
// consume O(1) memory, including when the budget ends after the first tile.
func (g Geometry) positions(step [2]int) iter.Seq2[int, int] {
	maxX, maxY := g.Size[0]-g.Window[0], g.Size[1]-g.Window[1]
	return func(yield func(int, int) bool) {
		for y := 0; ; y = min(y+step[1], maxY) {
			for x := 0; ; x = min(x+step[0], maxX) {
				if !yield(x, y) {
					return
				}
				if x == maxX {
					break
				}
			}
			if y == maxY {
				break
			}
		}
	}
}

// trim keeps each fixed edge on its outward-most tiles only. The intersections
// of two fixed edges therefore only occur at the corners of the full canvas.
func (g Geometry) trim(insets [4]int) Geometry {
	var delta [2]int
	for i := range 2 {
		origin := g.Bounds[i]
		start := g.Clip[i]
		scroll := g.Offset[i] - (start - origin)
		if scroll > 0 {
			g.Clip[i] = max(start, origin+insets[i])
		}
		if scroll+g.Window[i] < g.Size[i] {
			g.Clip[i+2] = min(g.Clip[i+2], origin+g.Window[i]-insets[i+2])
		}
		delta[i] = g.Clip[i] - start
		g.Offset[i] += delta[i]
	}
	g.Corners = shiftCorners(g.Corners, -float64(delta[0]), -float64(delta[1]))
	return g
}

func (g Geometry) insideCanvas() bool {
	for axis, p := range g.Offset {
		if p < 0 || p > g.Size[axis]-(g.Clip[axis+2]-g.Clip[axis]) {
			return false
		}
	}
	return !g.empty()
}

// Never persist RGB hidden underneath alpha, even if a caller uses transparent
// pixels to mark exclusions. The comparison engine recognizes this opaque color.
func crop(im *image.NRGBA, clip [4]int) (*image.NRGBA, error) {
	rect := image.Rect(clip[0], clip[1], clip[2], clip[3])
	if im == nil || rect.Empty() || !rect.In(im.Bounds()) {
		return nil, errors.New("视口边界已变化")
	}
	part := im.SubImage(rect).(*image.NRGBA)
	if part.Opaque() {
		return part, nil
	}
	out := image.NewNRGBA(rect)
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			c := part.NRGBAAt(x, y)
			if c.A != 255 {
				c = color.NRGBA{255, 0, 251, 255}
			}
			out.SetNRGBA(x, y, c)
		}
	}
	return out, nil
}

func discard(dir string, entry *comparison.CaptureRegion) error {
	if entry == nil {
		return nil
	}
	var err error
	for _, tile := range entry.Tiles {
		if e := os.Remove(filepath.Join(dir, tile.File)); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = errors.New("无法清理未采用的采集分块")
		}
	}
	return err
}

func (p TilePlan) exhausted() bool { return p.Budget != nil && *p.Budget <= 0 }

func (a *attempt) changed(g Geometry, x, y int) bool {
	if g.shape() == a.Before {
		return false
	}
	a.After = g.shape()
	a.Position = &[2]int{x, y}
	a.Scroll = &g.Scroll
	return true
}

func (a *attempt) scan(ctx context.Context, dir string, plan TilePlan, source TileSource, initial Geometry, entry *comparison.CaptureRegion) error {
	step, err := initial.stride(plan.Insets)
	if err != nil {
		return err
	}
	if initial.Window != [2]int{initial.Clip[2] - initial.Clip[0], initial.Clip[3] - initial.Clip[1]} {
		entry.Issues = append(entry.Issues, clipped)
	}
	index := 0
	for x, y := range initial.positions(step) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if index >= plan.MaxTiles || plan.exhausted() {
			entry.Issues = append(entry.Issues, limited)
			break
		}
		index++
		if source.OnTile != nil {
			source.OnTile(a.Number, index)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if plan.Budget != nil {
			*plan.Budget--
		}
		if index > 1 {
			if err := source.Scroll(ctx, x, y); err != nil {
				return err
			}
		}
		before, err := source.Measure(ctx)
		if err != nil {
			return err
		}
		if a.changed(before, x, y) {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		im, shotErr := source.Shot(ctx, before)
		if shotErr != nil && !errors.Is(shotErr, ErrUnstable) {
			return shotErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		after, err := source.Measure(ctx)
		if err != nil {
			return err
		}
		if a.changed(after, x, y) {
			return nil
		}
		if shotErr != nil || !reflect.DeepEqual(before, after) {
			entry.Issues = append(entry.Issues, fmt.Sprintf("位置 %d,%d 不稳定", x, y))
			continue
		}
		if err := checkCorners(after.Corners); err != nil {
			return err
		}
		tile := after.trim(plan.Insets)
		if !tile.insideCanvas() {
			entry.Issues = append(entry.Issues, "实际位置越界")
			continue
		}
		part, err := crop(im, tile.Clip)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		name := "part-" + rand.Text() + ".png"
		if err := comparison.SaveTileContext(ctx, dir, name, part); err != nil {
			return err
		}
		entry.Tiles = append(entry.Tiles, comparison.CaptureTile{
			File: name, X: tile.Offset[0], Y: tile.Offset[1], Corners: tile.Corners,
			Clip: tile.Clip[:], Scroll: tile.Scroll[:],
		})
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	last, err := source.Measure(ctx)
	if err != nil {
		return err
	}
	a.After = last.shape()
	return nil
}

func (a *attempt) run(ctx context.Context, dir string, plan TilePlan, source TileSource) (*comparison.CaptureRegion, error) {
	if !plan.exhausted() {
		if err := source.Scroll(ctx, 0, 0); err != nil {
			return nil, err
		}
	}
	initial, err := source.Measure(ctx)
	if err != nil {
		return nil, err
	}
	a.Before = initial.shape()
	if initial.empty() {
		a.After = a.Before
		a.Reason = "重新测量时容器不可见"
		return nil, nil
	}
	entry := &comparison.CaptureRegion{
		Size: initial.Size[:], Bounds: initial.Bounds[:], Insets: plan.Insets[:],
		FixedIncluded: new(true), Unknown: plan.Virtual, Single: plan.Single,
		Tiles: []comparison.CaptureTile{}, Issues: []string{},
	}
	if err := a.scan(ctx, dir, plan, source, initial, entry); err != nil {
		_ = discard(dir, entry)
		return nil, err
	}
	if a.Before != a.After {
		entry.Unknown = true
		entry.Issues = append(entry.Issues, drift)
	}
	a.Tiles = len(entry.Tiles)
	a.Covered, a.Conflicts, err = comparison.MeasureRegion(ctx, dir, entry)
	if err != nil {
		_ = discard(dir, entry)
		return nil, err
	}
	switch {
	case a.Before != a.After:
		a.Reason = drift
	case a.Conflicts > 0:
		a.Reason = "拼接冲突"
	case len(entry.Issues) > 0:
		a.Reason = entry.Issues[0]
	case a.Covered < entry.Size[0]*entry.Size[1]:
		a.Reason = "分块覆盖不足"
	default:
		a.Reason = complete
	}
	return entry, nil
}

// ScanTiles never combines evidence from different attempts. On failure, only
// an already completed and selected attempt may be returned for diagnostics.
// Callers must stop on error and must not report that region as complete.
func ScanTiles(ctx context.Context, dir string, plan TilePlan, source TileSource) (*comparison.CaptureRegion, error) {
	if source.Scroll == nil || source.Measure == nil || source.Shot == nil || dir == "" || plan.MaxTiles < 0 {
		return nil, errors.New("分块采集参数无效")
	}
	if plan.MaxTiles == 0 || plan.MaxTiles > 100 {
		plan.MaxTiles = 100
	}
	var best *comparison.CaptureRegion
	var history []attempt
	for round := 1; round <= 3; round++ {
		if err := ctx.Err(); err != nil {
			return best, err
		}
		if round > 1 {
			select {
			case <-ctx.Done():
				return best, ctx.Err()
			case <-time.After(time.Duration(round-1) * 200 * time.Millisecond):
			}
		}
		a := attempt{Number: round}
		entry, err := a.run(ctx, dir, plan, source)
		if err != nil {
			return best, err
		}
		if entry == nil && best == nil {
			return nil, errors.New("没有可见内容")
		}
		hitLimit := entry != nil && slices.Contains(entry.Issues, limited)
		history = append(history, a)
		if entry != nil && (best == nil || a.betterThan(history[best.Selected-1])) {
			entry.Selected = round
			best, entry = entry, best
		}
		if err := discard(dir, entry); err != nil {
			return best, err
		}
		best.Attempts, err = json.Marshal(history)
		if err != nil {
			return best, errGeometry
		}
		if source.OnAttempt != nil {
			if err := source.OnAttempt(best); err != nil {
				return best, err
			}
		}
		if err := ctx.Err(); err != nil {
			return best, err
		}
		if a.Reason == complete || a.Reason == clipped || hitLimit || plan.exhausted() {
			break
		}
	}
	return best, nil
}
