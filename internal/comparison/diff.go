package comparison

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"path/filepath"
	"slices"
)

var red = color.RGBA{215, 30, 58, 255}

func difference(a, b color.RGBA) int {
	return max(abs(int(a.R)-int(b.R)), abs(int(a.G)-int(b.G)), abs(int(a.B)-int(b.B)))
}

func box(r image.Rectangle) [4]int { return [4]int{r.Min.X, r.Min.Y, r.Dx(), r.Dy()} }

// Group eight-connected pixels. Limit the amount of detail in a noisy report,
// keeping the exact pixel count and the enclosing rectangle on fallback.
func components(ctx context.Context, pixels []byte, w int, all image.Rectangle) ([][4]int, error) {
	boxes := [][4]int{}
	var pending []int
	for i := range pixels {
		if i%65536 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if pixels[i] == 0 {
			continue
		}
		if len(boxes) == 500 {
			return [][4]int{box(all)}, nil
		}
		pixels[i] = 0
		pending = append(pending, i)
		var bounds image.Rectangle
		for len(pending) > 0 {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			k := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			x, y := k%w, k/w
			bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
			for row := max(0, y-1); row <= min(len(pixels)/w-1, y+1); row++ {
				for col := max(0, x-1); col <= min(w-1, x+1); col++ {
					j := row*w + col
					if pixels[j] != 0 {
						pixels[j] = 0
						pending = append(pending, j)
					}
				}
			}
		}
		boxes = append(boxes, box(bounds))
	}
	slices.SortFunc(boxes, func(a, b [4]int) int { return slices.Compare(a[:], b[:]) })
	return boxes, nil
}

func outline(im *image.RGBA, r image.Rectangle) {
	pen := image.NewUniform(color.RGBA{173, 0, 47, 255})
	l, t, u, b := r.Min.X, r.Min.Y, r.Max.X, r.Max.Y
	for _, line := range []image.Rectangle{
		image.Rect(l-2, t-2, u+2, t), image.Rect(l-2, b, u+2, b+2),
		image.Rect(l-2, t, l, b), image.Rect(u, t, u+2, b),
	} {
		draw.Draw(im, line, pen, image.Point{}, draw.Src)
	}
}

func comparePixels(ctx context.Context, row *Row, a, b *canvas, threshold int, prefix, dir string) error {
	rect := a.image.Rect.Intersect(b.image.Rect)
	w := rect.Dx()
	diff := image.NewRGBA(rect)
	pixels := make([]byte, w*rect.Dy())
	count := 0
	var all image.Rectangle
	for i := range pixels {
		if i%65536 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		x, y := i%w, i/w
		if a.flags[y*a.image.Rect.Dx()+x] != covered|visible || b.flags[y*b.image.Rect.Dx()+x] != covered|visible {
			diff.SetRGBA(x, y, color.RGBA{132, 145, 161, 255})
			continue
		}
		row.Comparable++
		p := b.image.RGBAAt(x, y)
		if difference(a.image.RGBAAt(x, y), p) > threshold {
			count++
			pixels[i] = 1
			all = all.Union(image.Rect(x, y, x+1, y+1))
			diff.SetRGBA(x, y, red)
		} else {
			diff.SetRGBA(x, y, color.RGBA{p.R/4 + 176, p.G/4 + 176, p.B/4 + 176, 255})
		}
	}
	for _, info := range row.Sides {
		info.Comparable = ratio(row.Comparable, info.Total, info.Coverage == nil)
	}
	if row.Comparable == 0 {
		row.Issues = append(row.Issues, "没有共同可比像素")
		return nil
	}
	row.Changed = &count
	boxes, err := components(ctx, pixels, w, all)
	if err != nil {
		return err
	}
	row.Boxes = boxes
	for _, v := range boxes {
		outline(diff, image.Rect(v[0], v[1], v[0]+v[2], v[1]+v[3]))
	}
	row.Image = prefix + "-diff.png"
	if err := writePNG(ctx, filepath.Join(dir, row.Image), diff); err != nil {
		return err
	}
	for i, v := range boxes[:min(3, len(boxes))] {
		if v[2] > 500 || v[3] > 300 {
			continue
		}
		crop := image.Rect(v[0]-104, v[1]-60, v[0]+v[2]+104, v[1]+v[3]+60).Intersect(rect)
		detail := Detail{Box: v}
		for j, im := range []*image.RGBA{a.image, b.image, diff} {
			file := fmt.Sprintf("%s-detail-%d-%s.png", prefix, i, []string{"before", "after", "diff"}[j])
			if err := writePNG(ctx, filepath.Join(dir, file), im.SubImage(crop)); err != nil {
				return err
			}
			detail.Files = append(detail.Files, file)
		}
		row.Details = append(row.Details, detail)
	}
	return nil
}
