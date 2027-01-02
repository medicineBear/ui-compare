package edge

import (
	"context"
	"errors"
	"time"

	"ui-compare/internal/capture"
)

// Only these fields may leave the browser session. Never retain a candidate
// label, custom element name, selector or a reference to the original node.
type dialogCandidate struct {
	Tag      string `json:"tag"`
	Reason   string `json:"reason"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Frames   int    `json:"frames"`
	HasTitle bool   `json:"hasTitle"`
}

type dialogList struct {
	Count int               `json:"count"`
	Items []dialogCandidate `json:"items"`
}

type DialogDiagnosis struct {
	Before   dialogList `json:"before"`
	After    dialogList `json:"after"`
	At       int64      `json:"at"`
	Mismatch string     `json:"mismatch,omitempty"`
}

type dialogMismatch string

func (e dialogMismatch) Error() string { return string(e) }

var errDiagnosis = errors.New("无法核对弹窗，请等待页面稳定，刷新标签页列表后重新诊断")

func (list *dialogList) sanitize() error {
	if list.Count < 0 || len(list.Items) != min(5, list.Count) {
		return errDiagnosis
	}
	for i := range list.Items {
		item := &list.Items[i]
		item.Tag = safeElementTag(item.Tag)
		switch item.Reason {
		case "dialog[open]", "role=dialog", "role=alertdialog", "aria-modal=true":
		default:
			return errDiagnosis
		}
		if min(item.Width, item.Height, item.Frames) < 0 {
			return errDiagnosis
		}
	}
	return nil
}

// Inspect only the two bound main documents, even before frame approval.
// Pin each isolated world to its loader, then recheck both before publishing.
func (s *session) diagnose(ctx context.Context, pair Pair) error {
	s.state.Diagnosis = nil
	if s.state.Bound == nil || *s.state.Bound != pair || len(s.bound) != 2 {
		return errors.New("请先核对并绑定旧版和新版标签页")
	}
	revision := s.revision
	result := &DialogDiagnosis{}
	for i, list := range []*dialogList{&result.Before, &result.After} {
		d := s.bound[i]
		tree, err := s.tree(ctx, d.sessionID)
		if err != nil {
			return err
		}
		f := tree.Frame
		if s.dirty || s.revision != revision || f.ParentID != "" || f.ID != d.frameID || f.LoaderID != d.loaderID ||
			f.URL+f.URLFragment != d.address || f.UnreachableURL != "" {
			return errDiagnosis
		}
		world, err := s.isolated(ctx, d.sessionID, f)
		if err == nil {
			err = s.evaluate(ctx, d.sessionID, world, "("+capture.Dialog+")({diagnose:true})", list)
		}
		if err == errLost {
			return err
		}
		if err != nil || list.sanitize() != nil {
			return errDiagnosis
		}
	}
	for i := range s.bound {
		if err := s.document(ctx, &s.bound[i]); err != nil {
			return err
		}
	}
	if s.dirty || revision != s.revision {
		return errDiagnosis
	}
	result.At = time.Now().UnixMilli()
	s.state.Diagnosis = result
	return nil
}
