package api

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type investmentPushRoundTrip func(*http.Request) (*http.Response, error)

func (f investmentPushRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestInvestmentPushAccessAndRouting(t *testing.T) {
	ts, c, d := newTestServer(t)
	defer d.Close()
	defer ts.Close()
	user := c.mustOK("GET", "/api/v1/auth/me", nil)["user_id"].(string)
	c.mailAPI.investmentPush = &http.Client{Transport: investmentPushRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("X-TinyNest-Subscriber") != fmt.Sprintf("tinynest_%x", sha256.Sum256([]byte(user))) {
			t.Error("upstream identity must come from the authenticated session")
		}
		status, body := 200, `{"public_key":"test-key","devices":[]}`
		if r.URL.Path == "/notifications/test" && r.Method == "POST" {
			status, body = 410, `{"detail":{"message":"浏览器订阅已过期，请重新启用"}}`
		} else if r.URL.Path != "/notifications" || r.Method != "GET" {
			t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL.Path)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	c.mailAPI.opts.InvestmentReviewOrigin = "https://research.example"
	resp, err := http.Get(ts.URL + investmentPushPath)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("anonymous status = %d", resp.StatusCode)
	}
	if got := c.mustOK("GET", investmentPushPath, nil); got["available"] != false {
		t.Fatalf("non-site-admin got %v", got)
	}
	if code, _ := c.do("POST", investmentPushPath+"/test", map[string]string{"id": "test"}); code != 403 {
		t.Fatalf("non-site-admin POST status = %d", code)
	}
	c.mailAPI.opts.InvestmentPushUserID = user
	if got := c.mustOK("GET", investmentPushPath, nil); got["public_key"] != "test-key" {
		t.Fatalf("explicitly enabled user status: %v", got)
	}
	c.mailAPI.opts.InvestmentPushUserID = ""
	if _, err := d.Exec("INSERT INTO site_administrators(user_id) VALUES(?)", user); err != nil {
		t.Fatal(err)
	}
	if got := c.mustOK("GET", investmentPushPath, nil); got["public_key"] != "test-key" {
		t.Fatalf("authorized status: %v", got)
	}
	if code, _ := c.doHeaders("POST", investmentPushPath+"/test", map[string]string{"id": "test"}, map[string]string{"X-CSRF-Token": "invalid"}); code != 403 {
		t.Fatalf("invalid CSRF status = %d", code)
	}
	if code, _ := c.do("POST", investmentPushPath+"/test", map[string]string{"id": "test"}); code != 410 {
		t.Fatalf("expired subscription status = %d", code)
	}
	if code, _ := c.do("POST", investmentPushPath+"/scan", map[string]string{"id": "test"}); code != 404 {
		t.Fatalf("unexpected path status = %d", code)
	}
	c.hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	scan := strings.Repeat("a", 32)
	resp, err = c.hc.Get(ts.URL + investmentPushPath + "/review?scan=" + scan)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if target := resp.Header.Get("Location"); resp.StatusCode != 302 || target != "https://research.example/static/wind.html?scan="+scan+"&view=suggestions" {
		t.Fatalf("review redirect status=%d target=%q", resp.StatusCode, target)
	}
}
