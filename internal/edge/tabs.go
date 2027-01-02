package edge

import (
	"crypto/rand"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Tab is safe to display locally. Key is scoped to one connection and never
// equals the CDP target ID. The complete address stays inside the Go session.
type Tab struct {
	Key    string `json:"key"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	Origin string `json:"origin"`
}

type Pair struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

type State struct {
	Diagnosis *DialogDiagnosis `json:"diagnosis,omitempty"`
	Connected bool             `json:"connected"`
	Managed   bool             `json:"managed"`
	Tabs      []Tab            `json:"tabs"`
	Total     int              `json:"total"`
	Skipped   map[string]int   `json:"skipped"`
	Stats     TabStats         `json:"stats"`
	Bound     *Pair            `json:"bound,omitempty"`
	Notice    string           `json:"notice,omitempty"`
	Probe     *Probe           `json:"probe,omitempty"`
}

// TabStats mirrors the legacy TabMonitor.counts summary without exposing any
// address, business title or CDP identity. Recovered is the CDP equivalent of
// the Playwright event backfill: page targets observed via target events that
// the current enumeration snapshot has not yet included (normally zero).
type TabStats struct {
	Recovered int `json:"recovered"`
	Opened    int `json:"opened"`
	Closed    int `json:"closed"`
	Navigated int `json:"navigated"`
}

// tabMonitor tracks ordinary page targets across one connection. Opened and
// closed are counted from the authoritative Target.getTargets enumeration, and
// the live set is fed by target events for the recovered (backfill) count.
type tabMonitor struct {
	opened, closed, navigated int
	seen                      map[string]bool // page target IDs ever identified
	gone                      map[string]bool // page target IDs already counted closed
	live                      map[string]bool // event-created pages not yet enumerated
	listed                    map[string]bool // page target IDs in the last enumeration snapshot
}

func (m *tabMonitor) note(id string) {
	if m.seen == nil {
		m.seen = map[string]bool{}
	}
	if m.seen[id] {
		return
	}
	m.seen[id] = true
	m.opened++
}

func (m *tabMonitor) destroyed(id string) {
	if m.seen[id] && !m.gone[id] {
		if m.gone == nil {
			m.gone = map[string]bool{}
		}
		m.gone[id] = true
		m.closed++
	}
	delete(m.live, id)
}

func (m *tabMonitor) created(id string) {
	m.note(id)
	if m.live == nil {
		m.live = map[string]bool{}
	}
	m.live[id] = true
}

type target struct {
	TargetID, Type, Subtype, BrowserContextID, Title, URL, ParentFrameID string
}

type page struct {
	tab      Tab
	targetID string
	address  string
}

func origin(raw string) (string, string) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", "地址格式无效"
	}
	switch u.Scheme {
	case "http", "https":
	case "edge", "chrome", "edge-extension", "chrome-extension", "devtools":
		return "", "浏览器内部页或扩展页"
	case "edge-error", "chrome-error":
		return "", "浏览器错误页"
	default:
		if raw == "" || (u.Scheme == "about" && (u.Opaque == "blank" || u.Opaque == "srcdoc")) {
			return "", "空白页"
		}
		return "", "非 HTTP(S) 页面"
	}
	if u.User != nil {
		return "", "地址含账号或密码"
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || strings.HasSuffix(u.Host, ":") || strings.ContainsAny(host, "%\\") {
		return "", "地址格式无效"
	}
	port := u.Port()
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", "端口无效"
		}
		if !(n == 80 && u.Scheme == "http" || n == 443 && u.Scheme == "https") {
			host = net.JoinHostPort(host, strconv.Itoa(n))
			return u.Scheme + "://" + host, ""
		}
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return u.Scheme + "://" + host, ""
}

func displayTitle(title string) string {
	// Edge may use the full address as the fallback title.
	title = strings.Join(strings.Fields(title), " ")
	if title == "" || strings.Contains(title, "://") || strings.ContainsAny(title, "?#=&@") {
		return "未命名页面"
	}
	runes := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, title))
	return string(runes[:min(80, len(runes))])
}

func (s *session) list(targets []target) {
	next := make(map[string]page)
	remote := make(map[string][]string)
	tabs := []Tab{}
	skipped := map[string]int{}
	total := 0
	current := map[string]bool{}
	for _, t := range targets {
		if t.Type == "iframe" && t.BrowserContextID == s.scope && t.TargetID != "" && t.ParentFrameID != "" {
			remote[t.ParentFrameID] = append(remote[t.ParentFrameID], t.TargetID)
		}
		if t.Type != "page" || t.Subtype != "" || t.BrowserContextID != s.scope || t.TargetID == "" {
			continue
		}
		total++
		current[t.TargetID] = true
		s.monitor.note(t.TargetID)
		host, reason := origin(t.URL)
		if reason != "" {
			skipped[reason]++
			continue
		}
		p, ok := s.pages[t.TargetID]
		if !ok {
			s.sequence++
			p = page{targetID: t.TargetID, tab: Tab{Number: s.sequence}}
		}
		if p.address != t.URL {
			if ok {
				s.monitor.navigated++
			}
			p.address = t.URL
			p.tab.Key = rand.Text()
		}
		p.tab.Origin = host
		p.tab.Title = displayTitle(t.Title)
		next[t.TargetID] = p
		tabs = append(tabs, p.tab)
	}
	slices.SortFunc(tabs, func(a, b Tab) int { return a.Number - b.Number })
	s.pages = next
	// Pages that dropped out of the enumeration since the last refresh closed.
	for id := range s.monitor.listed {
		if !current[id] {
			s.monitor.destroyed(id)
		}
	}
	s.monitor.listed = current
	recovered := 0
	for id := range s.monitor.live {
		if !current[id] {
			recovered++
		}
	}
	for _, ids := range remote {
		slices.Sort(ids)
	}
	for id := range s.inspected {
		if !slices.Equal(s.remote[id], remote[id]) {
			s.invalidateProbe()
			break
		}
	}
	s.remote = remote
	s.state.Tabs, s.state.Total, s.state.Skipped = tabs, total, skipped
	s.state.Stats = TabStats{Recovered: recovered, Opened: s.monitor.opened, Closed: s.monitor.closed, Navigated: s.monitor.navigated}
}

func (s *session) selected(key string) (page, error) {
	for _, p := range s.pages {
		if p.tab.Key == key {
			return p, nil
		}
	}
	return page{}, errChanged
}
