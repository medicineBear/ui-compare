package capture

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

var errConfigURL = errors.New("入口和授权来源必须使用不含账号或密码的有效 HTTP(S) 地址，请检查主机名和端口")

type sceneURL struct {
	origin, path, fragment string
	query                  url.Values
}

func parseSceneURL(raw string) (sceneURL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Scheme != "http" && u.Scheme != "https" ||
		strings.Contains(raw, `\`) || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return sceneURL{}, errConfigURL
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || strings.HasSuffix(u.Host, ":") || strings.ContainsAny(host, "%*[]") || strings.IndexFunc(host, unicode.IsSpace) >= 0 {
		return sceneURL{}, errConfigURL
	}
	if strings.HasPrefix(u.Host, "[") || strings.Contains(host, ":") {
		addr, err := netip.ParseAddr(host)
		if err != nil || !addr.Is6() || !strings.HasPrefix(u.Host, "[") {
			return sceneURL{}, errConfigURL
		}
		host = addr.String()
	}
	authority := host
	if strings.Contains(host, ":") {
		authority = "[" + host + "]"
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return sceneURL{}, errConfigURL
		}
		if !(port == 443 && u.Scheme == "https" || port == 80 && u.Scheme == "http") {
			authority = net.JoinHostPort(host, strconv.Itoa(port))
		}
	}
	// The original login flow treats ';' as query data, not as a separator.
	query, err := url.ParseQuery(strings.ReplaceAll(u.RawQuery, ";", "%3B"))
	if err != nil {
		return sceneURL{}, errConfigURL
	}
	return sceneURL{u.Scheme + "://" + authority, u.EscapedPath(), u.EscapedFragment(), query}, nil
}

func (c *Config) normalizeURLs() ([2]sceneURL, error) {
	var targets [2]sceneURL
	for i, raw := range []string{c.Before, c.After} {
		u, err := parseSceneURL(raw)
		if err != nil {
			return targets, err
		}
		targets[i] = u
	}
	allow := make([]string, 0, len(c.Allow))
	seen := map[string]bool{}
	for _, raw := range c.Allow {
		u, err := parseSceneURL(raw)
		if err != nil {
			return targets, err
		}
		if !seen[u.origin] {
			seen[u.origin] = true
			allow = append(allow, u.origin)
		}
	}
	c.Allow = allow
	return targets, nil
}

// SameTarget accepts login-added keys but requires the full multiset of
// configured values, including blanks and repetitions, and the same hash route.
func SameTarget(actual, expected string) bool {
	a, err := parseSceneURL(actual)
	if err != nil {
		return false
	}
	b, err := parseSceneURL(expected)
	if err != nil || a.origin != b.origin || a.fragment != b.fragment || strings.TrimRight(a.path, "/") != strings.TrimRight(b.path, "/") {
		return false
	}
	for key, required := range b.query {
		got := a.query[key]
		slices.Sort(got)
		slices.Sort(required)
		if !slices.Equal(got, required) {
			return false
		}
	}
	return true
}
