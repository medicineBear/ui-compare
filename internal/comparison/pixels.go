package comparison

import (
	"context"
	"errors"
	"image"
	"image/color"
	"math"
	"path/filepath"
)

const (
	covered byte = 1 << iota
	visible
	masked
	conflict
)

type canvas struct {
	image *image.RGBA
	flags []byte
	info  *Evidence
}

func validSize(w, h int) bool {
	return w > 0 && h > 0 && w <= maxPixels/h
}

func ratio(n, total int, unknown bool) *float64 {
	if unknown || total == 0 {
		return nil
	}
	r := float64(n) / float64(total)
	return &r
}

func fixedAreas(e *region) (*FixedCoverage, error) {
	if len(e.Insets) == 0 {
		return nil, nil
	}
	if len(e.Insets) != 4 {
		return nil, errors.New("固定边界格式错误")
	}
	for _, v := range e.Insets {
		if v < 0 || v > maxPixels {
			return nil, errors.New("固定边界超出区域")
		}
	}
	cols, rows := e.Insets[0]+e.Insets[2], e.Insets[1]+e.Insets[3]
	if cols+rows == 0 {
		return nil, nil
	}
	// Old paired v1 snapshots stored only the body. Singles included their edges.
	included := e.Single != nil
	if e.FixedIncluded != nil {
		included = *e.FixedIncluded
	}
	w, h := e.Size[0], e.Size[1]
	if included {
		w -= cols
		h -= rows
	}
	if w < 0 || h < 0 || !validSize(w+cols, h+rows) {
		return nil, errors.New("固定边界或完整画布超出范围")
	}
	f := &FixedCoverage{Included: included, Rows: Area{Total: w * rows}, Columns: Area{Total: h * cols}, Corners: Area{Total: rows * cols}}
	f.Total = f.Rows.Total + f.Columns.Total + f.Corners.Total
	return f, nil
}

func (c *canvas) summarize(ctx context.Context, unknown bool) error {
	info := c.info
	w, h := info.Size[0], info.Size[1]
	f := info.Fixed
	for i, flag := range c.flags {
		if i%65536 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		if flag&covered != 0 {
			info.Covered++
			if f != nil && f.Included {
				x, y := i%w, i/w
				col := x < info.Insets[0] || x >= w-info.Insets[2]
				row := y < info.Insets[1] || y >= h-info.Insets[3]
				switch {
				case col && row:
					f.Corners.Covered++
				case col:
					f.Columns.Covered++
				case row:
					f.Rows.Covered++
				}
			}
		}
		if flag&(masked|conflict) == conflict {
			info.Conflicts++
		}
		if flag != covered|visible {
			if flag&covered != 0 {
				info.Excluded++
			}
			c.image.SetRGBA(i%w, i/w, color.RGBA{210, 216, 224, 255})
		}
	}
	if f != nil {
		f.Covered = f.Rows.Covered + f.Columns.Covered + f.Corners.Covered
		for _, a := range []*Area{&f.Area, &f.Rows, &f.Columns, &f.Corners} {
			a.Coverage = ratio(a.Covered, a.Total, unknown)
		}
	}
	info.Coverage = ratio(info.Covered, info.Total, unknown)
	return nil
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

var marker = color.RGBA{255, 0, 251, 255}

// Check the original tile, never a previously expanded mask. The antialiased
// pink fringe is at most one pixel wide, including diagonal neighbours.
func isMasked(im *image.RGBA, x, y int, p color.RGBA) bool {
	if p == marker {
		return true
	}
	if int(min(p.R, p.B)) <= int(p.G)+3 || abs(int(p.R)-int(p.B)) > 12 {
		return false
	}
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if im.RGBAAt(x+dx, y+dy) == marker {
				return true
			}
		}
	}
	return false
}

func outsideCorner(x, y int, corners [][]float64) bool {
	for _, corner := range corners {
		cx, cy, dx, dy, rx, ry := corner[0], corner[1], corner[2], corner[3], corner[4], corner[5]
		if rx <= 0 || ry <= 0 {
			continue
		}
		u, v := (float64(x)+0.5-cx)*dx-0.5, (float64(y)+0.5-cy)*dy-0.5
		if u <= -1 || u >= rx || v <= -1 || v >= ry {
			continue
		}
		a, b := (rx-u)/rx, (ry-v)/ry
		if a*a+b*b > 1 {
			return true
		}
	}
	return false
}

func (c *canvas) add(ctx context.Context, t tile, im *image.RGBA) error {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	if t.X < 0 || t.Y < 0 || t.X > c.info.Size[0]-w || t.Y > c.info.Size[1]-h {
		return errors.New("分块坐标超出画布")
	}
	for _, v := range t.Corners {
		if len(v) != 6 || math.Abs(v[2]) != 1 || math.Abs(v[3]) != 1 {
			return errors.New("分块圆角格式错误")
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (t.Y+y)*c.info.Size[0] + t.X + x
			if (y*w+x)%65536 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			p := im.RGBAAt(x, y)
			c.flags[i] |= covered
			if isMasked(im, x, y, p) {
				c.flags[i] |= masked
			}
			if outsideCorner(x, y, t.Corners) {
				continue
			}
			if c.flags[i]&visible != 0 && c.image.RGBAAt(x+t.X, y+t.Y) != p {
				c.flags[i] |= conflict
			}
			c.image.SetRGBA(x+t.X, y+t.Y, p)
			c.flags[i] |= visible
		}
	}
	return nil
}

func assemble(ctx context.Context, folder string, e *region) (*canvas, error) {
	return assembleWith(ctx, e, func(name string) (*image.RGBA, error) {
		return readPNG(filepath.Join(folder, name))
	})
}

func assembleWith(ctx context.Context, e *region, read func(string) (*image.RGBA, error)) (*canvas, error) {
	fixed, err := fixedAreas(e)
	if err != nil {
		return nil, err
	}
	w, h := e.Size[0], e.Size[1]
	// A body-only snapshot may be paired with a full canvas. Project both
	// into full coordinates and leave unobserved edges uncovered.
	bodyOnly := fixed != nil && !fixed.Included
	if bodyOnly {
		w += e.Insets[0] + e.Insets[2]
		h += e.Insets[1] + e.Insets[3]
	}
	c := &canvas{image: image.NewRGBA(image.Rect(0, 0, w, h)), flags: make([]byte, w*h),
		info: &Evidence{Size: []int{w, h}, Bounds: e.Bounds, Tiles: len(e.Tiles), Total: w * h,
			Fixed: fixed, Insets: e.Insets, Attempts: e.Attempts, Selected: e.Selected}}
	for _, t := range e.Tiles {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		im, err := read(t.File)
		if err != nil {
			return nil, err
		}
		if bodyOnly {
			t.X += e.Insets[0]
			t.Y += e.Insets[1]
		}
		if err := c.add(ctx, t, im); err != nil {
			return nil, err
		}
	}
	return c, c.summarize(ctx, e.Unknown)
}
