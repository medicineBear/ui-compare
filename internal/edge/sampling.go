package edge

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"reflect"
	"time"

	"ui-compare/internal/capture"
)

func (d *liveDoc) measure(node objectID) (capture.Geometry, error) {
	var m capture.Measurement
	if err := d.value(node, capture.GeometryJS, &m); err != nil {
		return capture.Geometry{}, err
	}
	var owners []capture.Measurement
	for doc := d; doc.parent != nil; doc = doc.parent {
		var parent capture.Measurement
		if err := doc.parent.value(doc.owner, capture.GeometryJS, &parent); err != nil {
			return capture.Geometry{}, err
		}
		parent.SeparateSurface = doc.sid != doc.parent.sid && doc.run.env.DPR == 1
		owners = append(owners, parent)
	}
	return capture.ComposeGeometry(m, owners...)
}

func (p *livePage) activate() error {
	r := p.doc.run
	if err := r.activate(r.ctx, p.tab.targetID); err != nil {
		return err
	}
	if err := r.wait(80 * time.Millisecond); err != nil {
		return err
	}
	return r.guard()
}

type savedView struct {
	doc *liveDoc
	ref objectID
}

func (r *liveRun) preserve(fn func() error) (err error) {
	var saved []savedView
	var previous string
	defer func() {
		for i := len(saved) - 1; i >= 0; i-- {
			item := saved[i]
			var ok bool
			e := item.doc.value(item.ref, "function(){return this.restore()}", &ok)
			if e == errLost {
				err = e
				break
			}
			if (!ok || e != nil) && err == nil {
				err = errors.New("未能完整恢复滚动位置或临时样式，请核对现场")
			}
		}
		if previous != "" && err != errLost {
			if e := r.activate(r.ctx, previous); e != nil && err == nil {
				err = e
			}
		}
	}()
	for _, page := range r.pages {
		for _, doc := range page.frames {
			if doc.status != "ok" {
				continue
			}
			if doc.parent == nil {
				var focused bool
				if err := doc.eval("document.visibilityState==='visible'", &focused); err != nil {
					return err
				}
				if focused {
					previous = page.tab.targetID
				}
			}
			item, err := doc.ref("", capture.Preserve)
			if err != nil {
				return err
			}
			saved = append(saved, savedView{doc, item})
		}
	}
	return fn()
}

type placement struct {
	mask   capture.MaskResult
	offset image.Point
	clip   image.Rectangle
}

func bounds(clip [4]int) image.Rectangle {
	return image.Rectangle{Min: image.Pt(clip[0], clip[1]), Max: image.Pt(clip[2], clip[3])}
}

// Return only typed mask rectangles and rule numbers. If a single authorized
// document is unreadable, do not expose a screenshot to any consumer.
func (p *livePage) maskPositions(opts capture.MaskOptions) ([]placement, error) {
	var masks []placement
	for _, doc := range p.frames {
		if doc.status != "ok" {
			continue
		}
		script, err := opts.Expression(doc.required)
		if err != nil {
			return nil, err
		}
		var item placement
		if err = doc.eval(script, &item.mask); err != nil {
			if err == errLost {
				return nil, err
			}
			return nil, capture.ErrMask
		}
		if err = item.mask.Check(); err != nil {
			return nil, err
		}
		env := doc.run.env
		item.clip = image.Rect(0, 0, env.Width, env.Height)
		if doc.parent != nil {
			g, err := doc.parent.measure(doc.owner)
			if err != nil || g.Window != [2]int{item.mask.Width, item.mask.Height} {
				return nil, capture.ErrMask
			}
			item.offset = image.Pt(g.Bounds[0], g.Bounds[1])
			item.clip = bounds(g.Clip)
			if !item.clip.Empty() {
				item.clip = item.clip.Inset(-1)
			}
		} else if item.mask.Width != env.Width || item.mask.Height != env.Height {
			return nil, errDisplay
		}
		masks = append(masks, item)
	}
	return masks, nil
}

func (p *livePage) ready() (bool, error) {
	for _, doc := range p.frames {
		if doc.status != "ok" {
			continue
		}
		var ready bool
		if err := doc.eval(capture.Ready, &ready); err != nil {
			return false, err
		}
		if !ready {
			return false, nil
		}
	}
	return true, nil
}

// Page.captureScreenshot returns device pixels by default. Request an exact
// CSS-pixel viewport and reject any mismatch before applying CSS rectangles.
func (p *livePage) screenshot() (*image.NRGBA, error) {
	r := p.doc.run
	var view struct{ X, Y float64 }
	if err := p.doc.eval("({x:visualViewport.pageLeft,y:visualViewport.pageTop})", &view); err != nil {
		return nil, err
	}
	env := r.env
	params := map[string]any{"format": "png", "fromSurface": true, "captureBeyondViewport": false,
		"clip": map[string]any{"x": view.X, "y": view.Y, "width": env.Width, "height": env.Height, "scale": 1 / env.DPR}}
	var reply struct{ Data string }
	wire := r.ownerProtocol(p.tab.targetID)
	if wire == nil {
		return nil, errChanged
	}
	wire.ws.SetReadLimit(68 << 20)
	defer wire.ws.SetReadLimit(8 << 20)
	if err := r.call(r.ctx, p.doc.sid, "Page.captureScreenshot", params, &reply); err != nil {
		return nil, err
	}
	buf, err := base64.StdEncoding.DecodeString(reply.Data)
	if err != nil {
		return nil, errCommand
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(buf))
	if err != nil || cfg.Width != env.Width || cfg.Height != env.Height {
		return nil, errDisplay
	}
	data, err := png.Decode(bytes.NewReader(buf))
	if err != nil {
		return nil, errCommand
	}
	result := image.NewNRGBA(data.Bounds())
	draw.Draw(result, result.Bounds(), data, image.Point{}, draw.Src)
	if !result.Opaque() {
		return nil, capture.ErrMask
	}
	return result, nil
}

func samePixels(a, b *image.NRGBA, clip image.Rectangle) bool {
	if a == nil || b == nil || clip.Empty() || !clip.In(a.Bounds()) || !clip.In(b.Bounds()) {
		return false
	}
	for y := clip.Min.Y; y < clip.Max.Y; y++ {
		x0, x1 := a.PixOffset(clip.Min.X, y), b.PixOffset(clip.Min.X, y)
		n := clip.Dx() * 4
		if !bytes.Equal(a.Pix[x0:x0+n], b.Pix[x1:x1+n]) {
			return false
		}
	}
	return true
}

// Stable requires consecutive identical redacted samples with the same mask
// placement. Raw samples are never returned, persisted or sent to the WebView.
func (p *livePage) stable(opts capture.MaskOptions, clip image.Rectangle, region *regionTarget) (*image.NRGBA, []int, error) {
	r := p.doc.run
	if clip.Empty() || !clip.In(image.Rect(0, 0, r.env.Width, r.env.Height)) {
		return nil, nil, errors.New("选区超出当前视口")
	}
	var last *image.NRGBA
	var lastMasks []placement
	for range 12 {
		if err := r.wait(100 * time.Millisecond); err != nil {
			return nil, nil, err
		}
		if err := r.guard(); err != nil {
			return nil, nil, err
		}
		ok, err := p.ready()
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			last = nil
			continue
		}
		masks, err := p.maskPositions(opts)
		if err != nil {
			return nil, nil, err
		}
		if err := p.verifyRegion(region); err != nil {
			return nil, nil, localError(err)
		}
		if err = r.check(); err != nil {
			return nil, nil, err
		}
		img, err := p.screenshot()
		if err != nil {
			return nil, nil, err
		}
		if err = r.guard(); err != nil {
			return nil, nil, err
		}
		next, err := p.maskPositions(opts)
		if err != nil {
			return nil, nil, err
		}
		if err := p.verifyRegion(region); err != nil {
			return nil, nil, localError(err)
		}
		if !reflect.DeepEqual(masks, next) {
			last = nil
			continue
		}
		var hits []int
		for _, m := range masks {
			if err = m.mask.Apply(img, m.offset, m.clip); err != nil {
				return nil, nil, err
			}
			hits = append(hits, m.mask.Hits...)
		}
		if samePixels(last, img, clip) && reflect.DeepEqual(lastMasks, masks) {
			if err := r.check(); err != nil {
				return nil, nil, err
			}
			return img, hits, nil
		}
		last, lastMasks = img, masks
	}
	return nil, nil, capture.ErrUnstable
}
