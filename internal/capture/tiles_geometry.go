package capture

import (
	_ "embed"
	"errors"
	"math"
)

// GeometryJS measures an element or a frame owner in its own document.
// It can be used as a CDP functionDeclaration or called with an explicit element.
//
//go:embed scripts/geometry.js
var GeometryJS string

// HideOverlayJS returns a cleanup function. The caller must retain the handle
// and invoke it even if a subsequent measurement or screenshot fails.
//
//go:embed scripts/geometry_overlay.js
var HideOverlayJS string

const ScrollJS = `function(x, y) {
  if (!this.isConnected) throw Error('detached');
  this.scrollTo({left:x, top:y, behavior:'instant'});
  return true;
}`

// Measurement uses local CSS coordinates. Keep fractional origins within
// each rendering surface up to the next compositor boundary.
type Measurement struct {
	X, Y, L, T, R, D, SX, SY float64
	W, H, Width, Height      int
	Gutter                   [2]float64
	Corners                  [][]float64
	RTL, Unsupported         bool
	SeparateSurface          bool `json:"-"` // owner of an independently rasterized 1:1 child
}

// Geometry is the clipping and placement information for one scroll position.
// Clip is [left,top,right,bottom) in the top viewport; Bounds is [x,y,w,h]
// before clipping. Corner coordinates are relative to the top left of Clip.
type Geometry struct {
	Size    [2]int      `json:"size"`
	Window  [2]int      `json:"window"`
	Bounds  [4]int      `json:"bounds"`
	Clip    [4]int      `json:"clip"`
	Gutter  [2]float64  `json:"gutter"`
	Scroll  [2]float64  `json:"scroll"`
	Offset  [2]int      `json:"offset"`
	Corners [][]float64 `json:"corners,omitempty"`
}

var errGeometry = errors.New("滚动容器几何信息无效")

func checkCorners(corners [][]float64) error {
	for _, v := range corners {
		if len(v) != 6 || math.Abs(v[2]) != 1 || math.Abs(v[3]) != 1 || v[4] <= 0 || v[5] <= 0 {
			return errGeometry
		}
		for _, value := range v {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return errGeometry
			}
		}
	}
	return nil
}

func shiftCorners(corners [][]float64, x, y float64) [][]float64 {
	if len(corners) == 0 {
		return nil
	}
	out := make([][]float64, 0, len(corners))
	for _, v := range corners {
		out = append(out, []float64{v[0] + x, v[1] + y, v[2], v[3], v[4], v[5]})
	}
	return out
}

func snapSurface(pos, start, end float64, size int) (float64, float64, float64) {
	snapped := math.Floor(pos + 0.5)
	if math.Abs(start-pos) <= 1e-6 {
		start = snapped
	}
	if math.Abs(end-(pos+float64(size))) <= 1e-6 {
		end = snapped + float64(size)
	}
	return snapped, max(start, snapped), min(end, snapped+float64(size))
}

// ComposeGeometry converts a measurement to top-level CSS pixels. Supply
// frame owners from the closest parent outwards. An empty Clip is deliberate:
// if an element vanishes mid-round the caller must retain the drift diagnosis.
func ComposeGeometry(m Measurement, owners ...Measurement) (Geometry, error) {
	if m.RTL {
		return Geometry{}, errors.New("暂不支持 RTL 横向滚动")
	}
	if m.W < 0 || m.H < 0 || m.Width < 0 || m.Height < 0 {
		return Geometry{}, errGeometry
	}
	x, y := m.X, m.Y
	l, t := max(x, m.L), max(y, m.T)
	r, b := min(x+float64(m.W), m.R), min(y+float64(m.H), m.D)
	var corners [][]float64
	for i, p := range append([]Measurement{m}, owners...) {
		if p.Unsupported {
			return Geometry{}, errors.New("暂不支持旋转或缩放的容器")
		}
		for _, v := range [...]float64{p.X, p.Y, p.L, p.T, p.R, p.D, p.SX, p.SY, p.Gutter[0], p.Gutter[1]} {
			if math.IsNaN(v) || math.Abs(v) > 1<<30 {
				return Geometry{}, errGeometry
			}
		}
		if err := checkCorners(p.Corners); err != nil {
			return Geometry{}, err
		}
		if i != 0 {
			// A cross-process frame is composited as a separate surface.
			// At 1:1 scale its grid was already snapped in the child renderer.
			// Preserve genuinely clipped edges instead of rounding them out.
			if p.SeparateSurface {
				x, l, r = snapSurface(x, l, r, m.W)
				y, t, b = snapSurface(y, t, b, m.H)
			}
			x, y = x+p.X, y+p.Y
			l, t = max(p.L, l+p.X), max(p.T, t+p.Y)
			r, b = min(p.R, r+p.X), min(p.D, b+p.Y)
			corners = shiftCorners(corners, p.X, p.Y)
		}
		corners = append(corners, p.Corners...)
	}
	// Chromium snaps an unclipped client box to the nearest CSS pixel.
	// Rounding the top edge up unconditionally captures a line outside
	// fractional iframes and creates conflicts at every sticky boundary.
	ox, oy := int(math.Floor(x+0.5)), int(math.Floor(y+0.5))
	clip := [4]int{int(math.Ceil(l)), int(math.Ceil(t)), int(math.Floor(r)), int(math.Floor(b))}
	if math.Abs(l-x) <= 1e-6 {
		clip[0] = ox
	}
	if math.Abs(t-y) <= 1e-6 {
		clip[1] = oy
	}
	// Preserve the full client box if the trailing edge was not clipped.
	// Rounding both ends inwards would otherwise lose one row or column.
	if math.Abs(r-(x+float64(m.W))) <= 1e-6 {
		clip[2] = ox + m.W
	}
	if math.Abs(b-(y+float64(m.H))) <= 1e-6 {
		clip[3] = oy + m.H
	}
	return Geometry{
		Size: [2]int{m.Width, m.Height}, Window: [2]int{m.W, m.H}, Bounds: [4]int{ox, oy, m.W, m.H},
		Clip: clip, Gutter: m.Gutter, Scroll: [2]float64{m.SX, m.SY},
		Offset:  [2]int{int(math.RoundToEven(m.SX)) + clip[0] - ox, int(math.RoundToEven(m.SY)) + clip[1] - oy},
		Corners: shiftCorners(corners, -float64(clip[0]), -float64(clip[1])),
	}, nil
}
