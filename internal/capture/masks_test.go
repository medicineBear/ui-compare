package capture

import (
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestMaskNormalization(t *testing.T) {
	o := MaskOptions{ValueMasks: ValueMasks{Dates: true, Rules: []string{
		"  甲{编号} ", "甲{编号}", "B-{数字}", "日期{日期}", "{列}编号", "[a-z]+",
	}}}
	n, err := o.Normalize()
	if err != nil || n.IgnoreTime != "off" || !slices.Equal(n.ValueMasks.Rules, []string{"甲{编号}", "B-{数字}", "日期{日期}", "{列}编号", "[a-z]+"}) {
		t.Fatal("incorrect normalized rules")
	}
	if o.ValueMasks.Rules[0] != "  甲{编号} " {
		t.Fatal("changed original options")
	}
	stats := o.Stats([]int{2, 1, 2, 0, -1, 50})
	if stats == nil || !stats.Dates || stats.Count != 5 || !slices.Equal(stats.Hits, []int{0, 1, 2}) {
		t.Fatal("wrong mask stats")
	}
	data, _ := json.Marshal(stats)
	if strings.Contains(string(data), "编号") || strings.Contains(string(data), "rules") {
		t.Fatal("rule text entered statistics")
	}
	if (MaskOptions{}).Stats(nil) != nil {
		t.Fatal("unexpected empty statistics")
	}
	o.ValueMasks.Dates = false
	if len(o.Stats([]int{0}).Hits) != 0 {
		t.Fatal("dates were disabled")
	}
	for _, rule := range []string{"", "  ", "{数字}", "{日期}", "{编号}", "{列}", "A{列}", "{日期}B", "A{字段}", "A{数字}B{编号}", "\x00", "a\nb", strings.Repeat("x", 32769)} {
		_, err := (MaskOptions{ValueMasks: ValueMasks{Rules: []string{rule}}}).Normalize()
		if !errors.Is(err, ErrMask) || (strings.Contains(rule, "字段") && strings.Contains(err.Error(), "A{字段}")) {
			t.Fatal("accepted or leaked invalid rule")
		}
	}
	if _, err := (MaskOptions{IgnoreTime: "unknown"}).Normalize(); !errors.Is(err, ErrMask) {
		t.Fatal("unknown time option accepted")
	}
}

func TestMaskExpression(t *testing.T) {
	o := MaskOptions{IgnoreTime: "seconds", ValueMasks: ValueMasks{Rules: []string{`";</script>[a].*`}}}
	code, err := o.Expression([]string{`[title="synthetic"]`})
	if err != nil || strings.Contains(code, "</script>") || !strings.Contains(code, `\u003c/script\u003e`) || !strings.Contains(code, `"ignoreTime":"seconds"`) {
		t.Fatal("mask expression did not encode data safely")
	}
	if _, err := o.Expression([]string{"  "}); !errors.Is(err, ErrMask) {
		t.Fatal("empty required selector accepted")
	}
}

func TestMaskReplacementAndClipping(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	for i := range im.Pix {
		im.Pix[i] = 83
	}
	result := MaskResult{OK: true, Width: 10, Height: 10, Hits: []int{}, Rects: [][4]float64{{1.2, 2.5, 5.1, 5.9}}}
	if err := result.Apply(im, image.Pt(3, 1), image.Rect(5, 0, 9, 10)); err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 10; y++ {
		for x := 0; x < 10; x++ {
			want := color.NRGBA{83, 83, 83, 83}
			if x >= 5 && x < 9 && y >= 2 && y < 8 {
				want = color.NRGBA{255, 0, 251, 255}
			}
			if im.NRGBAAt(x, y) != want {
				t.Fatalf("mask geometry or RGB replacement failed at %d %d", x, y)
			}
		}
	}
}

func TestMaskFailureStopsBeforePainting(t *testing.T) {
	ok := MaskResult{OK: true, Width: 10, Height: 10, Hits: []int{}, Rects: [][4]float64{{0, 0, 2, 2}}}
	for _, reason := range []string{"password", "anchor", "limit", "private-input"} {
		m := ok
		m.Reason = reason
		if err := m.Check(); !errors.Is(err, ErrMask) || strings.Contains(err.Error(), "private-input") {
			t.Fatal("unsafe failed result")
		}
	}
	for _, rect := range [][4]float64{{0, 0, 0, 1}, {1, 1, 0, 2}, {0, 0, math.NaN(), 2}, {0, 0, 2, 11}, {-1, 1, 2, 2}} {
		im := image.NewNRGBA(image.Rect(0, 0, 10, 10))
		m := ok
		m.Rects = append(m.Rects, rect)
		if err := m.Apply(im, image.Point{}, im.Bounds()); !errors.Is(err, ErrMask) || im.NRGBAAt(0, 0).A != 0 {
			t.Fatal("invalid result was applied")
		}
	}
	for _, bad := range []MaskResult{{}, {OK: true}, {OK: true, Width: 10, Height: 10, Hits: []int{}}, {OK: true, Width: 10, Height: 10, Rects: [][4]float64{}}} {
		if bad.Check() == nil {
			t.Fatal("incomplete result accepted")
		}
	}
}
