package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"time"
)

const investmentPushPath = "/api/v1/investment-alerts"

var researchScanID = regexp.MustCompile(`^[a-f0-9]{32}$`)

func investmentPushClient(socket string) *http.Client {
	if !filepath.IsAbs(socket) {
		return nil
	}
	dialer := &net.Dialer{}
	return &http.Client{
		Timeout: 7 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socket)
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (a *API) registerInvestmentPush(mux *http.ServeMux) {
	a.register(mux, "GET "+investmentPushPath, a.requireAuth(a.handleInvestmentPush))
	a.register(mux, "POST "+investmentPushPath+"/{action}", a.requireAuth(a.handleInvestmentPush))
	a.register(mux, "GET "+investmentPushPath+"/review", a.requireAuth(a.handleInvestmentReview))
}

func (a *API) canUseInvestmentPush(r *http.Request) bool {
	p, _ := principal(r)
	return a.investmentPush != nil && (p.UserID == a.opts.InvestmentPushUserID || a.siteAdmin(r))
}

func (a *API) handleInvestmentPush(w http.ResponseWriter, r *http.Request) {
	if !a.canUseInvestmentPush(r) {
		if r.Method == http.MethodGet {
			writeJSON(w, 200, map[string]bool{"available": false})
		} else {
			writeErr(w, 403, "investment_push_unavailable", "当前账号未开放投资研究提醒")
		}
		return
	}
	upstreamPath := "/notifications"
	var body []byte
	if r.Method == http.MethodPost {
		action := r.PathValue("action")
		switch action {
		case "subscribe", "disable", "test":
			upstreamPath += "/" + action
		default:
			writeErr(w, 404, "not_found", "提醒操作不存在")
			return
		}
		var err error
		body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
		if err != nil || !json.Valid(body) {
			writeErr(w, 400, "bad_request", "提醒设置格式无效")
			return
		}
	}
	p, _ := principal(r)
	req, err := http.NewRequestWithContext(r.Context(), r.Method, "http://investment-push"+upstreamPath, bytes.NewReader(body))
	if err != nil {
		internalErr(w, err)
		return
	}
	req.Header.Set("X-TinyNest-Subscriber", fmt.Sprintf("tinynest_%x", sha256.Sum256([]byte(p.UserID))))
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.investmentPush.Do(req)
	if err != nil {
		writeErr(w, 503, "investment_push_unavailable", "投资研究推送暂不可用")
		return
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 8193))
	if err != nil || len(payload) > 8192 || !json.Valid(payload) {
		writeErr(w, 502, "investment_push_unavailable", "投资研究推送返回异常")
		return
	}
	if resp.StatusCode == 200 {
		writeJSON(w, 200, json.RawMessage(payload))
		return
	}
	var problem struct{ Detail struct{ Message string } }
	_ = json.Unmarshal(payload, &problem)
	switch resp.StatusCode {
	case 400, 404, 409, 410, 429:
		if problem.Detail.Message != "" {
			writeErr(w, resp.StatusCode, "investment_push_error", problem.Detail.Message)
			return
		}
	case 422:
		writeErr(w, 400, "bad_request", "提醒设置格式无效")
		return
	}
	writeErr(w, 503, "investment_push_unavailable", "投资研究推送暂不可用")
}

func (a *API) handleInvestmentReview(w http.ResponseWriter, r *http.Request) {
	if !a.canUseInvestmentPush(r) {
		writeErr(w, 403, "forbidden", "当前账号未开放投资研究提醒")
		return
	}
	scan := r.URL.Query().Get("scan")
	if !researchScanID.MatchString(scan) {
		writeErr(w, 400, "bad_request", "建议批次无效")
		return
	}
	origin, err := url.Parse(a.opts.InvestmentReviewOrigin)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil {
		writeErr(w, 503, "investment_push_unavailable", "投资研究详情暂不可用")
		return
	}
	target := url.URL{Scheme: origin.Scheme, Host: origin.Host, Path: "/static/wind.html",
		RawQuery: url.Values{"view": {"suggestions"}, "scan": {scan}}.Encode()}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target.String(), http.StatusFound)
}
