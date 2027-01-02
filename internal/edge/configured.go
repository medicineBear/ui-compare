package edge

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"ui-compare/internal/capture"
)

type Question func(prompt string) (string, error)

var errBinding = errors.New("未绑定两张不同的获准页面")

// StartConfigured is for an interactive CLI only. The caller supplies a
// validated scene and owns Shutdown. A zero port launches both profiles.
func StartConfigured(ctx context.Context, cfg *capture.Config, port int, ask Question) (*Manager, Access, error) {
	var m *Manager
	var err error
	if port != 0 {
		answer, e := ask("请确认这是获准使用、仅监听本机的专用 Edge 实例 [y/N] ")
		if e != nil {
			return nil, Access{}, e
		}
		if !strings.EqualFold(answer, "y") {
			return nil, Access{}, errors.New("未确认专用 Edge 实例")
		}
		m = New()
		_, err = m.Do(ctx, "connect", Request{Port: port, Confirmed: true})
	} else {
		m, err = launchPair(ctx, false)
	}
	if err != nil {
		if m != nil {
			m.Shutdown()
		}
		return nil, Access{}, err
	}
	a, err := m.prepareConfig(ctx, cfg, ask)
	if err != nil {
		m.Shutdown()
		return nil, Access{}, err
	}
	return m, a, nil
}

func (m *Manager) prepareConfig(ctx context.Context, cfg *capture.Config, ask Question) (Access, error) {
	s := m.active
	urls := [2]string{cfg.Before, cfg.After}
	if s.profiles != nil {
		for i, url := range urls {
			if err := s.openEntry(ctx, i, url); err != nil {
				return Access{}, err
			}
		}
		if _, err := ask("请在两个 Edge 窗口完成人工登录。回车后未到目标页的一侧将重新打开配置地址，q 取消："); err != nil {
			return Access{}, err
		}
	}
	var alternatives [2]bool
	for {
		pair, err := s.pickPair(ctx, urls, alternatives, ask)
		if err != nil {
			return Access{}, err
		}
		if pair != (Pair{}) {
			if err = s.bind(ctx, pair); err != nil {
				return Access{}, err
			}
			if s.profiles != nil {
				for _, d := range s.bound {
					metrics := map[string]any{"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": false}
					if err = s.call(ctx, d.sessionID, "Emulation.setDeviceMetricsOverride", metrics, nil); err != nil {
						return Access{}, err
					}
				}
			}
			a, err := m.reviewConfig(ctx, cfg, pair, ask)
			if err != nil || a.Confirmed {
				return a, err
			}
			// Only an already authorized probe can classify a login page.
			// Do not inspect other candidates before the operator chooses one.
			if report := s.state.Probe; s.profiles != nil && report != nil {
				for i, page := range []*PageInfo{&report.Before, &report.After} {
					for _, f := range page.Frames {
						alternatives[i] = alternatives[i] || f.Password
					}
				}
			}
			if err = s.clear(ctx, ""); err != nil {
				return Access{}, err
			}
		} else if _, err = ask("未到达配置地址，请完成登录或检查目标页。回车重试，q 取消："); err != nil {
			return Access{}, err
		}
	}
}

func (s *session) pickPair(ctx context.Context, urls [2]string, alternatives [2]bool, ask Question) (Pair, error) {
	var chosen [2]string
	for i, url := range urls {
		var matches []page
		expected, _ := origin(url)
		for attempt := 0; ; attempt++ {
			if err := s.refresh(ctx); err != nil {
				return Pair{}, err
			}
			for _, t := range s.state.Tabs {
				if t.Key == chosen[0] || t.Origin != expected {
					continue
				}
				p, err := s.selected(t.Key)
				if err != nil {
					return Pair{}, err
				}
				if s.profiles != nil {
					if (s.ownerProtocol(p.targetID) == s.protocol) != (i == 0) || !capture.SameTarget(p.address, url) {
						continue
					}
					if !alternatives[i] && p.targetID == s.profiles.original[i] {
						matches = []page{p}
						break
					}
				}
				matches = append(matches, p)
			}
			if s.profiles == nil || len(matches) > 0 || attempt == 20 {
				break
			}
			if attempt == 0 {
				if err := s.openEntry(ctx, i, url); err != nil {
					return Pair{}, err
				}
			}
			select {
			case <-ctx.Done():
				return Pair{}, ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
		if len(matches) == 0 && s.profiles != nil {
			return Pair{}, nil
		}
		if alternatives[i] && len(matches) > 1 {
			// Offer new tabs first. Keep the original as an explicit option
			// in case login completed there while the prompt was visible.
			for j, p := range matches {
				if p.targetID == s.profiles.original[i] {
					copy(matches[j:], matches[j+1:])
					matches[len(matches)-1] = p
					break
				}
			}
		}
		for j, p := range matches {
			if err := s.activate(ctx, p.targetID); err != nil {
				return Pair{}, err
			}
			if s.profiles == nil || len(matches) > 1 || alternatives[i] && p.targetID != s.profiles.original[i] {
				answer, err := ask(fmt.Sprintf("%s 候选 %d/%d。确认绑定当前前台页？[y/N] ", sides[i], j+1, len(matches)))
				if err != nil {
					return Pair{}, err
				}
				if !strings.EqualFold(answer, "y") {
					continue
				}
			}
			if !capture.SameTarget(p.address, url) {
				return Pair{}, nil
			}
			chosen[i] = p.tab.Key
			break
		}
		if chosen[i] == "" {
			return Pair{}, errBinding
		}
	}
	return Pair{Before: chosen[0], After: chosen[1]}, nil
}

// The configuration is an upper bound, never an implicit grant. Each
// approval round is tied to the exact documents returned by the probe.
func approvedSources(report *Probe, allow []string) ([]string, error) {
	var sources []string
	for _, page := range []*PageInfo{&report.Before, &report.After} {
		for _, f := range page.Frames {
			if f.Status != "approval" {
				continue
			}
			if f.Source == "" || !slices.Contains(allow, f.Source) {
				return nil, errors.New("配置未授权全部可见框架来源，请核对 allow")
			}
			if !slices.Contains(sources, f.Source) {
				sources = append(sources, f.Source)
			}
		}
	}
	return sources, nil
}

func (m *Manager) reviewConfig(ctx context.Context, cfg *capture.Config, pair Pair, ask Question) (Access, error) {
	req := Request{Pair: pair}
	for {
		st, err := m.Do(ctx, "probe", req)
		if err != nil {
			return Access{}, err
		}
		report := st.Probe
		if report == nil {
			return Access{}, errReview
		}
		if report.Blocked != "" {
			_, err = ask(report.Blocked + "。回车重新检查，q 取消：")
			return Access{}, err
		}
		if report.Token != "" {
			sources, err := approvedSources(report, cfg.Allow)
			if err != nil {
				return Access{}, err
			}
			if len(sources) == 0 {
				return Access{}, errReview
			}
			answer, err := ask("请确认已获准探测本轮框架来源 " + strings.Join(sources, "、") + " [y/N] ")
			if err != nil {
				return Access{}, err
			}
			if !strings.EqualFold(answer, "y") {
				return Access{}, errors.New("未授权框架来源")
			}
			req.Key, req.Confirmed = report.Token, true
			continue
		}
		if report.Review == "" {
			return Access{}, errReview
		}
		answer, err := ask("如需比较弹窗，请先在两侧打开并回车重新检查。请核对页面、记录和权限一致，已获授权、数据脱敏且可只读操作。输入 YES 继续，回车重新检查，q 取消：")
		if err != nil || answer != "YES" {
			return Access{}, err
		}
		return Access{Pair: pair, Review: report.Review, Confirmed: true}, nil
	}
}
