package edge

import (
	"errors"
	"slices"

	"ui-compare/internal/capture"
	"ui-compare/internal/comparison"
)

var (
	errDialog = errors.New("弹窗或选区已变化，请确认两侧页面后重试")
	errLocate = errors.New("页面元素缺失或定位不唯一")
	errState  = errors.New("两侧业务状态不同或已改变，请检查记录、筛选条件和展开状态")
)

type element struct {
	doc *liveDoc
	id  objectID
}

func (el element) measure() (capture.Geometry, error) { return el.doc.measure(el.id) }

type dialogScope struct {
	expected   objectID
	root       objectID
	tag, label string
	revision   int
}

func (p *livePage) bindScope(selector string, manual objectID, group string) error {
	d := p.doc
	fn := "function(selector,manual){const result=(" + capture.Dialog + ")( {selector,manual:manual||null} ); return {selector,manual:manual||null,expected:result}}"
	params := d.params(fn, "", selector, manual)
	params["objectGroup"] = group
	id, err := d.object(params)
	if err != nil {
		return err
	}
	return p.useScope(id)
}

// The retained object binds the original DOM node and label. Only the
// short, sanitized preview label can be sent to the local UI.
func (p *livePage) useScope(id objectID) error {
	var state struct {
		Has, Valid bool
		Tag, Label string
	}
	err := p.doc.value(id, `function(){const {root,label}=this.expected;
		return {valid:"root" in this.expected,has:!!root,tag:root?.localName || '',label:label||''}}`, &state)
	if err != nil {
		return err
	}
	if !state.Valid {
		return errSelection
	}
	p.scope = dialogScope{expected: id, tag: state.Tag, label: state.Label}
	if state.Has {
		p.scope.root, err = p.doc.ref(id, "function(){return this.expected.root}")
	}
	return err
}

func (r *liveRun) automatic(scope string, selectors [2]string) error {
	if scope != "" && scope != "auto" && scope != "page" && scope != "dialog" {
		return errors.New("请选择自动识别、主页面或弹窗")
	}
	for i, page := range r.pages {
		if err := page.activate(); err != nil {
			return err
		}
		if err := page.bindScope(selectors[i], "", r.group); err != nil {
			if err == errSelection {
				return dialogMismatch(titles[i] + "存在多个独立弹窗，请关闭无关弹窗或手动点选")
			}
			return err
		}
	}
	a, b := r.pages[0].scope, r.pages[1].scope
	switch {
	case (a.root == "") != (b.root == ""):
		found := titles[0]
		if a.root == "" {
			found = titles[1]
		}
		return dialogMismatch("只有" + found + "识别到弹窗，请在两侧打开对应画面")
	case a.root != "" && scope == "page":
		return dialogMismatch("主页面仍有可见弹窗，请先关闭或切换范围")
	case a.root == "" && (scope == "dialog" || selectors != [2]string{}):
		return dialogMismatch("未找到对应弹窗，请先打开或使用手动选区")
	case a.label != "" && b.label != "" && a.label != b.label:
		return dialogMismatch("弹窗标题不一致，请核对业务记录")
	}
	return r.guard()
}

func (p *livePage) verifyScope() error {
	if p.scope.expected != "" {
		var valid bool
		err := p.doc.value(p.scope.expected, "function(){return ("+capture.Dialog+")(this)}", &valid)
		if err == errLost {
			return err
		}
		if err != nil || !valid {
			return errDialog
		}
	}
	if p.state != nil {
		var current string
		err := p.state.doc.value(p.state.id, "function(css){return ("+capture.Locate+")(css)===this?this.innerText.trim():''}", &current, p.stateSelector)
		if err == errLost {
			return err
		}
		if err != nil || current == "" || current != p.baseline {
			return errState
		}
	}
	return nil
}

const includesNode = `function(node){
	if (!this.isConnected || !node?.isConnected) return false;
	for (let e=node;e;e=e.parentElement||e.getRootNode().host) if(e===this) return true;
	return false
}`

func (p *livePage) contains(el element) (bool, error) {
	for el.doc.parent != nil {
		el = element{el.doc.parent, el.doc.owner}
	}
	if el.doc != p.doc {
		return false, errFrameChange
	}
	if p.scope.root == "" {
		return true, nil
	}
	var inside bool
	err := p.doc.value(p.scope.root, includesNode, &inside, el.id)
	return inside, err
}

// A frame may keep its CDP identity while its DOM selector moves to a
// different owner. Remember every step used by state and required masks.
func (d *liveDoc) pinOwners(path []string, failure error) {
	for i := len(path) - 1; i >= 0; i-- {
		if d.ownerSelectors == nil {
			d.ownerSelectors = make(map[string]error)
		}
		if d.ownerSelectors[path[i]] != capture.ErrMask {
			d.ownerSelectors[path[i]] = failure
		}
		d = d.parent
	}
}

func (d *liveDoc) checkOwnerSelectors() error {
	for selector, failure := range d.ownerSelectors {
		var same bool
		err := d.parent.value(d.owner, "function(css){return ("+capture.Locate+")(css)===this}", &same, selector)
		if err == errLost {
			return err
		}
		if err != nil || !same {
			return failure
		}
	}
	return nil
}

func (d *liveDoc) locate(selector string, structural bool) (element, error) {
	fn := capture.Locate
	if structural {
		// Discovery emits a full path from document. Avoid rescanning every
		// shadow root for each of the automatically discovered regions.
		fn = "function(path){return (" + capture.Locate + ")(path,[document])}"
	}
	id, err := d.ref("", fn, selector)
	if err == errCommand {
		return element{}, errLocate
	}
	return element{doc: d, id: id}, err
}

func (p *livePage) descend(path []string) (*liveDoc, error) {
	doc := p.doc
	for _, selector := range path {
		el, err := doc.locate(selector, false)
		if err != nil {
			return nil, err
		}
		var next *liveDoc
		for _, candidate := range p.frames {
			if candidate.parent != doc || candidate.status != "ok" {
				continue
			}
			var same bool
			if err := doc.value(el.id, "function(owner){return this===owner}", &same, candidate.owner); err != nil {
				return nil, err
			}
			if same {
				next = candidate
				break
			}
		}
		if next == nil {
			return nil, errors.New("配置的框架未获准、已隐藏或不存在")
		}
		doc = next
	}
	return doc, nil
}

// All non-geometric identity fields are transient. Never write a raw
// discovered node to a snapshot, log, API response or screenshot report.
type discovered struct {
	Region
	Selector, Key, Label, Role string
}

type regionTarget struct {
	element
	meta       capture.Candidate
	frame      int
	extent     [2]int
	visible    bool
	insets     [4]int
	virtual    bool
	selector   string
	frames     []string
	structural bool // discovery paths start at document, as in liveDoc.locate
}

type planned struct {
	regionTarget
	key    string
	single *comparison.Single
}

type inventory struct {
	items          []regionTarget
	frames         int
	frameRows      []map[string]any // snapshot summary, no locators
	records        []discoveryFrame
	skipped        int
	skippedRegions int
}

func (in inventory) candidates() []capture.Candidate {
	items := make([]capture.Candidate, len(in.items))
	for i, t := range in.items {
		items[i] = t.meta
	}
	return items
}

func (p *livePage) discover() (inventory, error) {
	var result inventory
	paths := map[*liveDoc][]string{}
	labels := map[*liveDoc][]string{}
	for _, d := range p.frames {
		if err := d.run.check(); err != nil {
			return result, err
		}
		record := discoveryFrame{Frame: d.index, Status: "ok", Visible: true, Frames: []string{}}
		var root objectID
		if d.parent == nil {
			root = p.scope.root
		} else {
			inside, err := p.contains(element{d.parent, d.owner})
			if err != nil {
				return result, err
			}
			if !inside {
				continue
			}
			var host discovered
			if err = d.parent.value(d.owner, "function(){return ("+capture.Discover+")(this,false,true).frames[0]}", &host); err != nil {
				return result, err
			}
			record.Parent = &d.parent.index
			record.Visible = host.Visible
			label := host.Key
			if label == "" {
				label = host.Label
			}
			paths[d] = append(slices.Clone(paths[d.parent]), host.Selector)
			labels[d] = append(slices.Clone(labels[d.parent]), label)
			result.frames++
			record.Frames = capture.Target{Frames: paths[d]}.Structural().Frames
			record.Depth = len(record.Frames)
		}
		// Only inspect the owner in the authorized parent. Never evaluate
		// discovery scripts inside a skipped document.
		if d.status != "ok" {
			record.Status = "skipped"
			switch d.status {
			case "hidden":
				record.Reason = "隐藏或零尺寸"
				record.Visible = false
			case "empty":
				record.Reason = "无 src 的空白文档"
			default:
				return result, errFrameChange
			}
			result.records = append(result.records, record)
			result.skipped++
			continue
		}
		var data struct{ Regions []discovered }
		fn := "function(scope){return (" + capture.Discover + ")(scope||null,false,true)}"
		if err := d.value("", fn, &data, root); err != nil {
			return result, err
		}
		if len(data.Regions)+len(result.items) > 1000 {
			return result, errors.New("滚动区域过多，请缩小对比范围")
		}
		record.ScrollCount = len(data.Regions)
		record.ScrollCandidates = record.ScrollCount
		result.records = append(result.records, record)
		result.frameRows = append(result.frameRows, map[string]any{"frame": d.index, "depth": len(paths[d]), "scrollCandidates": len(data.Regions)})
		for _, item := range data.Regions {
			target := regionTarget{frame: d.index, extent: item.Extent, visible: item.Visible,
				insets: item.Insets, virtual: item.Virtual, selector: item.Selector, frames: paths[d], structural: true,
				meta: capture.Candidate{Kind: item.Kind, Axes: item.Axes, Viewport: item.Viewport, Framed: d.parent != nil,
					Key: item.Key, Label: item.Label, Role: item.Role, Context: labels[d]}}
			if !item.Visible {
				target.meta.Skip = "当前不可见"
			} else {
				el, err := d.locate(item.Selector, true)
				if err == errLocate {
					target.meta.Skip = "定位失败或不唯一"
				} else if err != nil {
					return result, err
				} else {
					inside, err := p.contains(el)
					if err != nil {
						return result, err
					}
					if !inside {
						return result, errDialog
					}
					target.element = el
				}
			}
			if target.meta.Skip != "" {
				result.skippedRegions++
			}
			result.items = append(result.items, target)
		}
	}
	return result, nil
}
