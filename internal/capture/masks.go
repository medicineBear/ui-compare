package capture

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"ui-compare/internal/comparison"
)

// MaskOptions is for private configuration and in-memory requests only.
// Always use Stats, never the options themselves, in evidence and reports.
type MaskOptions struct {
	IgnoreTime   string     `json:"ignoreTime"`
	DefaultMasks bool       `json:"defaultMasks"`
	ValueMasks   ValueMasks `json:"valueMasks"`
}

type ValueMasks struct {
	Dates bool     `json:"dates"`
	Rules []string `json:"rules"`
}

var ErrMask = errors.New("遮挡检查失败，已停止截图")

func maskError(reason string) error {
	return fmt.Errorf("%w（%s）", ErrMask, reason)
}

// Element rules match literal class or tag names only. They never accept CSS
// combinators, pseudo classes, attribute selectors or script expressions.
func elementRuleName(text string) (bool, string) {
	if name, ok := strings.CutPrefix(text, "class:"); ok {
		return true, name
	}
	if name, ok := strings.CutPrefix(text, "tag:"); ok {
		return true, name
	}
	return false, ""
}

func validElementRuleName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// Normalize keeps the original v1 numbering after trimming and deduplicating.
// Placeholders do not permit regular expressions or JavaScript.
func (o MaskOptions) Normalize() (MaskOptions, error) {
	switch o.IgnoreTime {
	case "":
		o.IgnoreTime = "off"
	case "off", "seconds", "time":
	default:
		return MaskOptions{}, maskError("时间模式无效")
	}
	seen := make(map[string]bool)
	clean := []string{}
	size := 0
	for i, text := range o.ValueMasks.Rules {
		text = strings.TrimSpace(text)
		if text == "" || !utf8.ValidString(text) || strings.IndexFunc(text, unicode.IsControl) >= 0 {
			return MaskOptions{}, maskError(fmt.Sprintf("第 %d 条规则应为单行可显示文字", i+1))
		}
		if element, name := elementRuleName(text); element {
			if !validElementRuleName(name) {
				return MaskOptions{}, maskError(fmt.Sprintf("第 %d 条 class/tag 规则只支持字母、数字、连字符和下划线", i+1))
			}
		} else if strings.ContainsAny(text, "{}") {
			valid := false
			for _, token := range []string{"{数字}", "{编号}", "{日期}", "{列}"} {
				if token == "{列}" && strings.HasPrefix(text, token) || token != "{列}" && strings.HasSuffix(text, token) {
					valid = len(text) > len(token)
				}
			}
			if !valid || strings.Count(text, "{") != 1 || strings.Count(text, "}") != 1 {
				return MaskOptions{}, maskError(fmt.Sprintf("第 %d 条规则请在占位符前填写前缀，或使用 {列}表头名", i+1))
			}
		}
		if !seen[text] {
			size += len(text)
			if len(clean) >= 256 || size > 32<<10 {
				return MaskOptions{}, maskError("规则最多 256 条，合计不超过 32 KiB")
			}
			seen[text] = true
			clean = append(clean, text)
		}
	}
	o.ValueMasks.Rules = clean
	return o, nil
}

// Stats accepts only IDs present in the normalized rule list. ID 0 is dates.
func (o MaskOptions) Stats(hits []int) *comparison.MaskStats {
	o, err := o.Normalize()
	if err != nil || (!o.ValueMasks.Dates && len(o.ValueMasks.Rules) == 0) {
		return nil
	}
	m := &comparison.MaskStats{Dates: o.ValueMasks.Dates, Count: len(o.ValueMasks.Rules), Hits: []int{}}
	for _, id := range hits {
		if id == 0 && m.Dates || id > 0 && id <= m.Count {
			m.Hits = append(m.Hits, id)
		}
	}
	slices.Sort(m.Hits)
	m.Hits = slices.Compact(m.Hits)
	return m
}

//go:embed scripts/time_ranges.js
var maskText string

//go:embed scripts/masks.js
var maskGeometry string

// Expression is only for a verified frame's isolated world. JSON encoding
// ensures that rules and required CSS selectors remain values, never source.
func (o MaskOptions) Expression(required []string) (string, error) {
	o, err := o.Normalize()
	if err != nil {
		return "", err
	}
	if required == nil {
		required = []string{}
	}
	for _, s := range required {
		if strings.TrimSpace(s) == "" || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
			return "", maskError("指定遮挡选择器无效")
		}
	}
	args, err := json.Marshal(struct {
		MaskOptions
		Required []string `json:"required"`
	}{o, required})
	if err != nil {
		return "", ErrMask
	}
	return "(" + maskGeometry + ")(" + string(args) + ", (" + maskText + "), (" + Locate + "))", nil
}

// MaskResult contains only CSS coordinates relative to the frame viewport
// (left, top, right, bottom) and rule numbers. Its zero value is a failure.
type MaskResult struct {
	OK     bool         `json:"ok"`
	Reason string       `json:"reason,omitempty"`
	Width  int          `json:"width"`
	Height int          `json:"height"`
	Rects  [][4]float64 `json:"rects"`
	Hits   []int        `json:"hits"`
}

func (m MaskResult) Check() error {
	if !m.OK || m.Reason != "" {
		switch m.Reason {
		case "password":
			return maskError("存在可见密码或验证码输入框，请完成登录")
		case "anchor":
			return maskError("强制遮挡锚点未能唯一定位")
		case "limit":
			return maskError("当前视口的遮挡范围过多")
		default:
			return ErrMask
		}
	}
	if m.Width <= 0 || m.Height <= 0 || m.Width > 1<<24 || m.Height > 1<<24 ||
		m.Rects == nil || m.Hits == nil || len(m.Rects) > 20000 {
		return ErrMask
	}
	for _, r := range m.Rects {
		if !(0 <= r[0] && r[0] < r[2] && r[2] <= float64(m.Width) &&
			0 <= r[1] && r[1] < r[3] && r[3] <= float64(m.Height)) {
			return ErrMask
		}
	}
	for _, id := range m.Hits {
		if id < 0 || id > 256 {
			return ErrMask
		}
	}
	return nil
}

// Apply must run on the full CSS viewport before cropping, encoding or
// writing any evidence. offset and clip are in top-level CSS coordinates.
// Paint over RGB as well as alpha. The v1 stitcher excludes this marker.
func (m MaskResult) Apply(img *image.NRGBA, offset image.Point, clip image.Rectangle) error {
	if err := m.Check(); err != nil {
		return err
	}
	if img == nil || img.Bounds().Empty() {
		return ErrMask
	}
	limit := clip.Intersect(img.Bounds())
	if limit.Empty() {
		return nil
	}
	marker := image.NewUniform(color.NRGBA{R: 255, B: 251, A: 255})
	for _, r := range m.Rects {
		// Round outwards, with one extra CSS pixel for antialiased edges
		// and fractional frame offsets.
		rect := image.Rect(int(math.Floor(r[0]))-1, int(math.Floor(r[1]))-1,
			int(math.Ceil(r[2]))+1, int(math.Ceil(r[3]))+1)
		draw.Draw(img, rect.Add(offset).Intersect(limit), marker, image.Point{}, draw.Src)
	}
	return nil
}
