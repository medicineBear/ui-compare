package edge

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"ui-compare/internal/capture"
)

// The full CDP identity, including any inline data, is private to this session.
// A navigation, replacement or reparenting must not inherit a previous grant.
type frame struct {
	ID, ParentID, LoaderID, URL, URLFragment, SecurityOrigin, UnreachableURL string
}

type frameTree struct {
	Frame       frame
	ChildFrames []frameTree
}

func (p *protocol) tree(ctx context.Context, sid string) (frameTree, error) {
	var result struct{ FrameTree frameTree }
	err := p.call(ctx, sid, "Page.getFrameTree", nil, &result)
	return result.FrameTree, err
}

func (t *frameTree) find(id string) *frameTree {
	if t.Frame.ID == id {
		return t
	}
	for i := range t.ChildFrames {
		if found := t.ChildFrames[i].find(id); found != nil {
			return found
		}
	}
	return nil
}

type host struct {
	Hidden, Srcdoc, HasSrc, BlankSrc, Lazy bool
}

type FrameInfo struct {
	Depth     int      `json:"depth"`
	Source    string   `json:"source,omitempty"`
	Kind      string   `json:"kind,omitempty"`
	Status    string   `json:"status"`
	Reason    string   `json:"reason,omitempty"`
	Password  bool     `json:"password,omitempty"`
	Regions   []Region `json:"regions,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
}

// Classify the committed document, never its owner's src. Only about documents
// inheriting a verified parent origin can use the parent's permission.
func classify(f frame, h host, main, parent string) FrameInfo {
	var row FrameInfo
	if h.Hidden {
		return FrameInfo{Status: "hidden", Reason: "隐藏或零尺寸"}
	}
	if f.UnreachableURL != "" {
		return FrameInfo{Status: "blocked", Reason: "框架加载失败"}
	}
	raw, _, _ := strings.Cut(f.URL, "#")
	base, _, _ := strings.Cut(raw, "?")
	if f.URL == "" || f.LoaderID == "" || base == "about:blank" && (h.Srcdoc || h.HasSrc && !h.BlankSrc) {
		reason := "未指定 src，当前文档尚未就绪"
		if h.Srcdoc {
			reason = "内联文档尚未就绪"
		} else if h.HasSrc {
			reason = "已指定 src，当前文档尚未就绪"
		}
		if h.Lazy {
			reason = "延迟加载，请滚动到该区域后重试"
		}
		return FrameInfo{Status: "loading", Reason: reason}
	}
	safeOrigin, _ := origin(f.SecurityOrigin)
	switch {
	case base == "about:blank" || base == "about:srcdoc":
		row.Kind = base
		row.Source = safeOrigin
		if safeOrigin != "" && safeOrigin == parent {
			return row
		}
	case strings.HasPrefix(raw, "data:"):
		row.Kind = "data:"
	case strings.HasPrefix(raw, "blob:null/"):
		row.Kind = "blob:null"
	default:
		address := f.URL
		if strings.HasPrefix(raw, "blob:") {
			address = strings.TrimPrefix(address, "blob:")
			row.Kind = "blob"
		}
		var reason string
		row.Source, reason = origin(address)
		if reason != "" {
			return FrameInfo{Status: "blocked", Reason: reason}
		}
		if safeOrigin != "" && safeOrigin != row.Source {
			return FrameInfo{Status: "blocked", Reason: "文档来源不一致"}
		}
		if safeOrigin == "" {
			row.Kind = "隔离来源"
		} else if row.Source != main && row.Kind == "" {
			row.Kind = "跨源"
		}
		if row.Source == main && safeOrigin == main {
			return row
		}
	}
	row.Status = "approval"
	row.Reason = "仅限本次探测"
	return row
}

var errFrameChange = errors.New("页面或框架已变化，请待加载稳定后重新探测")

func (p *protocol) isolated(ctx context.Context, sid string, f frame) (int, error) {
	var world struct{ ExecutionContextID int }
	err := p.call(ctx, sid, "Page.createIsolatedWorld", map[string]any{
		"frameId": f.ID, "worldName": "UICompare.readonly",
	}, &world)
	if err != nil {
		return 0, err
	}
	// Pin the world before checking the loader again. A later navigation
	// destroys the context; never fall back to the default execution world.
	tree, err := p.tree(ctx, sid)
	if err != nil {
		return 0, err
	}
	current := tree.find(f.ID)
	if world.ExecutionContextID <= 0 || current == nil || current.Frame != f {
		return 0, errFrameChange
	}
	return world.ExecutionContextID, nil
}

func (p *protocol) jsValue(ctx context.Context, sid, method string, args map[string]any, out any) error {
	var reply struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails json.RawMessage
	}
	args["returnByValue"] = true
	args["silent"] = true
	if err := p.call(ctx, sid, method, args, &reply); err != nil {
		return err
	}
	v := reply.Result.Value
	if reply.ExceptionDetails != nil || string(v) == "null" || json.Unmarshal(v, out) != nil {
		return errCommand
	}
	return nil
}

func (p *protocol) evaluate(ctx context.Context, sid string, world int, expression string, out any) error {
	return p.jsValue(ctx, sid, "Runtime.evaluate", map[string]any{
		"contextId": world, "expression": expression, "timeout": 2000,
	}, out)
}

// Resolve the actual DOM owner in its approved parent's isolated world.
// No URL, CSS selector or same-title heuristic is used to join the two.
func (p *protocol) owner(ctx context.Context, sid string, world int, id string) (host, error) {
	object, err := p.ownerObject(ctx, sid, world, id, "")
	if err != nil {
		return host{}, err
	}
	var h host
	err = p.jsValue(ctx, sid, "Runtime.callFunctionOn", map[string]any{
		"objectId": object, "functionDeclaration": capture.Owner,
	}, &h)
	if err != errLost {
		if release := p.call(ctx, sid, "Runtime.releaseObject", map[string]string{"objectId": object}, nil); release == errLost {
			return host{}, release
		}
	}
	return h, err
}

func (p *protocol) ownerObject(ctx context.Context, sid string, world int, id, group string) (string, error) {
	var node struct{ BackendNodeID int }
	if err := p.call(ctx, sid, "DOM.getFrameOwner", map[string]string{"frameId": id}, &node); err != nil {
		return "", err
	}
	var ref struct{ Object struct{ ObjectID string } }
	if err := p.call(ctx, sid, "DOM.resolveNode", map[string]any{
		"backendNodeId": node.BackendNodeID, "executionContextId": world, "objectGroup": group,
	}, &ref); err != nil {
		return "", err
	}
	if ref.Object.ObjectID == "" {
		return "", errCommand
	}
	return ref.Object.ObjectID, nil
}
