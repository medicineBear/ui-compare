package fixtures

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func demo(t *testing.T, complex, login, dialog bool) *Site {
	t.Helper()
	site, err := New(complex, login, dialog)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(site.Close)
	return site
}

// Exercise the actual loopback listener without redirects or a system proxy.
func fetch(t *testing.T, url, method, host, cookie string, want int) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		t.Fatalf("HTTP status %d; wanted %d", res.StatusCode, want)
	}
	if res.Header.Get("Cache-Control") != "no-store" || !strings.Contains(res.Header.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatal("missing cache or origin restrictions")
	}
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSimpleSite(t *testing.T) {
	if _, err := New(false, true, false); err == nil {
		t.Fatal("login accepted on simple fixture")
	}
	if _, err := New(false, false, true); err == nil {
		t.Fatal("dialog accepted on simple fixture")
	}
	site := demo(t, false, false, false)
	if _, ok := site.Options(); !ok {
		t.Fatal("invalid generated site")
	}
	for i, root := range []string{site.Before, site.After} {
		inner := site.Allow[0] + "/" + sides[i] + "/inner"
		top := fetch(t, root, "GET", "", "", 200)
		if !strings.Contains(top, `title="outer" srcdoc=`) || !strings.Contains(top, inner) || !strings.Contains(top, `<input`) {
			t.Fatal("missing inline frame, cross-site target or synthetic input")
		}
		grid := fetch(t, inner, "GET", "", "", 200)
		for _, css := range []string{"width:840px;height:620px", "width:2440px;height:100px", "width:40px;height:1800px", "left:100px;top:510px;width:40px;height:20px"} {
			if !strings.Contains(grid, css) {
				t.Fatal("grid layout drift")
			}
		}
		if strings.Contains(grid, "background:tomato") != (i == 1) {
			t.Fatal("wrong synthetic delta")
		}
	}
	for _, path := range []string{"?", "?q=1", "inner", "%69nner", "../after/", "unknown"} {
		fetch(t, site.Before+path, "GET", "", "", 404)
	}
	fetch(t, site.Before, "GET", "unexpected.test", "", 404)
	fetch(t, site.Before, "POST", "", "", 404)
	fetch(t, site.Allow[0]+"/before/", "GET", "", "", 404)
	if site.Owns(site.Before+"unknown") || site.Owns(site.Before+"?x=1") {
		t.Fatal("unregistered route accepted")
	}
	site.Close()
	if _, ok := site.Options(); ok || site.Owns(site.Before) {
		t.Fatal("closed server can still be used for automatic grants")
	}
}

func TestLoginStages(t *testing.T) {
	site := demo(t, true, true, true)
	marker := regexp.MustCompile(`document\.cookie='([^;]+); Path=/([a-z]+)/;`)
	for i, root := range []string{site.Before, site.After} {
		side := sides[i]
		embedded := site.Allow[0] + "/" + side + "/east/1"
		fetch(t, embedded, "GET", "", "", 404)
		login := fetch(t, root, "GET", "", "", 200)
		match := marker.FindStringSubmatch(login)
		if len(match) != 3 || match[2] != side || !strings.Contains(login, "data-demo-login") || strings.Contains(login, "<input") {
			t.Fatal("unexpected login form")
		}
		fetch(t, root+"east/0", "GET", "", "", 404)
		if i == 0 {
			page := fetch(t, root+"home", "GET", "", match[1], 200)
			if !strings.Contains(page, "当前位于首页") || strings.Contains(page, "href=") {
				t.Fatal("the home fixture must require target recovery without a link")
			}
			fetch(t, embedded, "GET", "", "", 404)
		}
		page := fetch(t, root, "GET", "", match[1], 200)
		if !strings.Contains(page, "<h1>订单处理中心</h1>") || !strings.Contains(page, "data-demo-open") || !strings.Contains(page, `<dialog aria-label="订单详情">`) {
			t.Fatal("missing modal action or orders page")
		}
		fetch(t, embedded, "GET", "", "", 200)
	}
	want := map[string][]string{"before": {"login", "home", "orders"}, "after": {"login", "orders"}}
	got := site.Steps()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected steps %v", got)
	}
	got["before"][0] = "modified"
	if !reflect.DeepEqual(site.Steps(), want) {
		t.Fatal("login history is mutable")
	}
}

func TestExportProtectsExistingFiles(t *testing.T) {
	for _, file := range []string{"before.html", "after.html", "matching.json", "matching.html"} {
		dir := t.TempDir()
		path := filepath.Join(dir, file)
		if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
		var err error
		if strings.HasPrefix(file, "matching.") {
			err = SaveScore(dir, Grade(nil, nil, [2][]string{}, false))
		} else {
			err = Export(dir, false)
		}
		if err == nil {
			t.Fatal("expected existing-file error")
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != "original" {
			t.Fatal("original was replaced")
		}
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != 1 {
			t.Fatal("partial export remained")
		}
	}
}
