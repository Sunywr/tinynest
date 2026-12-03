package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

type researchTestTransport func(*http.Request) (*http.Response, error)

func (transport researchTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return transport(r)
}

func TestMarketProxyShadowsQuoteWithoutChangingResponse(t *testing.T) {
	t.Setenv("RESEARCH_SHADOW_SOCKET", "/unused-in-test")
	fields := make([]string, 31)
	fields[3] = "41.50"
	fields[30] = "20261203145000"
	provider := "v_sh600036=\"" + strings.Join(fields, "~") + "\";"
	previousMarket := marketClient
	previousResearch := researchShadowHTTP
	previousLogger := slog.Default()
	t.Cleanup(func() {
		marketClient = previousMarket
		researchShadowHTTP = previousResearch
		slog.SetDefault(previousLogger)
	})
	var logs bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	marketClient = &http.Client{Transport: researchTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "qt.gtimg.cn" {
			t.Fatalf("unexpected market host: %s", r.URL.Host)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(provider))}, nil
	})}
	researchShadowHTTP = &http.Client{Transport: researchTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/market/quotes" {
			t.Fatalf("unexpected internal route: %s", r.URL.Path)
		}
		body := `{"snapshot_id":"test-snapshot","quotes":[{"security_id":"sh600036","price":"41.500","observed_at":"2026-12-03T14:50:00+08:00"}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/?source=https%3A%2F%2Fqt.gtimg.cn%2Fq%3Dsh600036", nil)
	(&API{}).handleStockMarket(recorder, request)
	if recorder.Code != 200 || recorder.Body.String() != provider {
		t.Fatalf("unexpected proxy response: %d %q", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(logs.String(), "snapshot=test-snapshot outcome=match") {
		t.Fatalf("missing shadow result: %s", logs.String())
	}
}

func TestMarketProxyResearchLiveCanary(t *testing.T) {
	if os.Getenv("RESEARCH_LIVE_CANARY") != "1" || os.Getenv("RESEARCH_SHADOW_SOCKET") == "" {
		t.Skip("requires explicitly enabled production-host research socket canary")
	}
	var logs bytes.Buffer
	previousLogger := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previousLogger) })
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/?source=https%3A%2F%2Fqt.gtimg.cn%2Fq%3Dsh600036%2Csh510300%2Csh113052", nil)
	(&API{}).handleStockMarket(recorder, request)
	t.Log(logs.String())
	if recorder.Code != http.StatusOK || strings.Count(logs.String(), "research_quote_shadow") != 3 {
		t.Fatalf("unexpected canary response %d or missing shadow rows", recorder.Code)
	}
	if strings.Contains(logs.String(), "outcome=price_mismatch") {
		t.Fatal("same-source prices diverged at the same observed time")
	}
}

func TestMarketProxyPilotFallsBackOnUnavailableOrMixedBatch(t *testing.T) {
	t.Setenv("RESEARCH_SHADOW_SOCKET", "/unused-in-test")
	t.Setenv("RESEARCH_PREFER_PILOT", "1")
	previousMarket, previousResearch := marketClient, researchShadowHTTP
	t.Cleanup(func() { marketClient, researchShadowHTTP = previousMarket, previousResearch })
	upstreamCalls, pilotCalls := 0, 0
	pilotStatus := http.StatusOK
	marketClient = &http.Client{Transport: researchTestTransport(func(r *http.Request) (*http.Response, error) {
		upstreamCalls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("legacy"))}, nil
	})}
	researchShadowHTTP = &http.Client{Transport: researchTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/market/tencent-quotes" {
			pilotCalls++
			if symbols := r.URL.Query().Get("symbols"); symbols != "sh600036" && symbols != "sh600036,sz000002" {
				t.Fatalf("unexpected shared market request: %s", r.URL)
			}
			return &http.Response{StatusCode: pilotStatus, Body: io.NopCloser(strings.NewReader("v_sh600036=\"shared\";"))}, nil
		}
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	request := func(encoded string) string {
		recorder := httptest.NewRecorder()
		(&API{}).handleStockMarket(recorder, httptest.NewRequest(http.MethodGet,
			"/?source=https%3A%2F%2Fqt.gtimg.cn%2Fq%3D"+encoded, nil))
		if recorder.Code != 200 {
			t.Fatalf("unexpected proxy status: %d", recorder.Code)
		}
		return recorder.Body.String()
	}
	if got := request("sh600036"); got != "v_sh600036=\"shared\";\n" || upstreamCalls != 0 {
		t.Fatalf("expected shared result without an upstream call, got %q", got)
	}
	pilotStatus = http.StatusServiceUnavailable
	if got := request("sh600036"); got != "legacy" {
		t.Fatalf("expected legacy fallback, got %q", got)
	}
	if got := request("sh600036%2Csz000002"); got != "legacy" || pilotCalls != 3 || upstreamCalls != 2 {
		t.Fatalf("expected uncovered batch to fall back, got %q (pilot=%d upstream=%d)", got, pilotCalls, upstreamCalls)
	}
}

func TestMarketProxyDailyPilotUsesRequestedRawShape(t *testing.T) {
	t.Setenv("RESEARCH_SHADOW_SOCKET", "/unused-in-test")
	t.Setenv("RESEARCH_PREFER_PILOT_DAILY", "1")
	previousMarket, previousResearch := marketClient, researchShadowHTTP
	t.Cleanup(func() { marketClient, researchShadowHTTP = previousMarket, previousResearch })
	upstreamCalls, sharedCalls := 0, 0
	marketClient = &http.Client{Transport: researchTestTransport(func(r *http.Request) (*http.Response, error) {
		upstreamCalls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("legacy"))}, nil
	})}
	researchShadowHTTP = &http.Client{Transport: researchTestTransport(func(r *http.Request) (*http.Response, error) {
		sharedCalls++
		if r.URL.Path != "/v1/market/tencent-daily" ||
			r.URL.Query().Get("symbol") != "sh510300" ||
			r.URL.Query().Get("adjustment") != "raw" ||
			r.URL.Query().Get("count") != "75" {
			t.Fatalf("unexpected shared daily request: %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("shared"))}, nil
	})}
	read := func(encodedQuery string) string {
		recorder := httptest.NewRecorder()
		source := "https%3A%2F%2Fweb.ifzq.gtimg.cn%2Fappstock%2Fapp%2Fkline%2Fkline%3Fparam%3D" + encodedQuery
		(&API{}).handleStockMarket(recorder, httptest.NewRequest(http.MethodGet, "/?source="+source, nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("unexpected proxy status: %d", recorder.Code)
		}
		return recorder.Body.String()
	}
	if got := read("sh510300%2Cday%2C%2C%2C75"); got != "shared" {
		t.Fatalf("expected shared daily bars, got %q", got)
	}
	if got := read("sh510300%2Cday%2C2026-01-01%2C%2C75"); got != "legacy" || sharedCalls != 1 || upstreamCalls != 1 {
		t.Fatalf("expected dated request to bypass the pilot, got %q", got)
	}
}

func TestMarketProxyMixedQuoteFetchesOnlyMissing(t *testing.T) {
	t.Setenv("RESEARCH_SHADOW_SOCKET", "/unused-in-test")
	t.Setenv("RESEARCH_PREFER_PILOT", "1")
	beforeMarket, beforeResearch := marketClient, researchShadowHTTP
	t.Cleanup(func() { marketClient, researchShadowHTTP = beforeMarket, beforeResearch })
	marketClient = &http.Client{Transport: researchTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/q=sh600000" {
			t.Fatalf("expected only uncovered symbol upstream, got %q", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("v_sh600000=\"legacy\";"))}, nil
	})}
	researchShadowHTTP = &http.Client{Transport: researchTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/market/tencent-quotes" {
			return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		if r.URL.Query().Get("partial") != "1" {
			t.Fatal("expected subset mode")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("v_sh600036=\"shared\";"))}, nil
	})}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/?source=https%3A%2F%2Fqt.gtimg.cn%2Fq%3Dsh600000%2Csh600036", nil)
	(&API{}).handleStockMarket(recorder, request)
	if got := recorder.Body.String(); recorder.Code != 200 || got != "v_sh600000=\"legacy\";\nv_sh600036=\"shared\";\n" {
		t.Fatalf("unexpected merged response %d %q", recorder.Code, got)
	}
}

func TestMarketProxyResearchPreferredLiveCanary(t *testing.T) {
	if os.Getenv("RESEARCH_LIVE_CANARY") != "1" ||
		os.Getenv("RESEARCH_PREFER_PILOT") != "1" ||
		os.Getenv("RESEARCH_PREFER_PILOT_DAILY") != "1" {
		t.Skip("requires explicitly enabled production-host research pilot")
	}
	var logs bytes.Buffer
	previousLogger := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previousLogger) })
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	for _, source := range []string{
		"https://qt.gtimg.cn/q=sh600000,sh600036",
		"https://web.ifzq.gtimg.cn/appstock/app/kline/kline?param=sh510300,day,,,75",
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/?source="+url.QueryEscape(source), nil)
		(&API{}).handleStockMarket(recorder, request)
		if recorder.Code != http.StatusOK || recorder.Body.Len() == 0 {
			t.Fatalf("unexpected canary status %d", recorder.Code)
		}
	}
	t.Log(logs.String())
	if !strings.Contains(logs.String(), "research_quote_pilot source=shared count=1 upstream_count=1") ||
		!strings.Contains(logs.String(), "research_daily_pilot source=shared") {
		t.Fatal("expected a real partial quote hit and a real closed daily hit")
	}
}

func TestMarketProxySharesOnlyRequestedCompanyDisclosures(t *testing.T) {
	t.Setenv("RESEARCH_SHADOW_SOCKET", "/unused-in-test")
	t.Setenv("RESEARCH_PREFER_DISCLOSURES", "1")
	beforeMarket, beforeResearch := marketClient, researchShadowHTTP
	t.Cleanup(func() { marketClient, researchShadowHTTP = beforeMarket, beforeResearch })
	direct, shared := 0, 0
	marketClient = &http.Client{Transport: researchTestTransport(func(r *http.Request) (*http.Response, error) {
		direct++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("legacy"))}, nil
	})}
	researchShadowHTTP = &http.Client{Transport: researchTestTransport(func(r *http.Request) (*http.Response, error) {
		shared++
		if r.URL.Path != "/v1/research/eastmoney" || r.URL.Query().Get("code") != "600036" {
			t.Fatalf("unexpected disclosure request: %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("shared"))}, nil
	})}
	check := func(report string) string {
		params := url.Values{"reportName": {report}, "filter": {"(SECURITY_CODE=\"600036\")"},
			"pageNumber": {"1"}, "pageSize": {"48"}, "sortColumns": {"REPORT_DATE"}, "sortTypes": {"-1"}, "columns": {"ALL"}, "source": {"WEB"}, "client": {"WEB"}}
		source := "https://datacenter-web.eastmoney.com/api/data/v1/get?" + params.Encode()
		recorder := httptest.NewRecorder()
		(&API{}).handleStockMarket(recorder, httptest.NewRequest(http.MethodGet, "/?source="+url.QueryEscape(source), nil))
		if recorder.Code != 200 {
			t.Fatalf("unexpected proxy status %d: %s", recorder.Code, recorder.Body.String())
		}
		return recorder.Body.String()
	}
	if check("RPT_F10_FINANCE_MAINFINADATA") != "shared" || check("RPT_SHAREBONUS_DET") != "shared" ||
		check("RPT_F10_ORG_BASICINFO") != "legacy" || direct != 1 || shared != 2 {
		t.Fatalf("unexpected disclosure routing: direct=%d shared=%d", direct, shared)
	}
}

func TestMarketProxyLiveDisclosureEvidence(t *testing.T) {
	if os.Getenv("RESEARCH_LIVE_CANARY") != "1" || os.Getenv("RESEARCH_PREFER_DISCLOSURES") != "1" {
		t.Skip("requires explicitly enabled issuer-evidence canary")
	}
	for _, code := range []string{"600036", "000001"} {
		for _, report := range []string{"RPT_F10_FINANCE_MAINFINADATA", "RPT_SHAREBONUS_DET"} {
			args := url.Values{"reportName": {report}, "filter": {"(SECURITY_CODE=\"" + code + "\")"},
				"pageNumber": {"1"}, "pageSize": {"48"}, "sortColumns": {"REPORT_DATE"},
				"sortTypes": {"-1"}, "columns": {"ALL"}, "source": {"WEB"}, "client": {"WEB"}}
			target := "https://datacenter-web.eastmoney.com/api/data/v1/get?" + args.Encode()
			recorder := httptest.NewRecorder()
			(&API{}).handleStockMarket(recorder, httptest.NewRequest(http.MethodGet, "/?source="+url.QueryEscape(target), nil))
			var result struct {
				SourceID string `json:"research_source_id"`
				Result   struct {
					Data []struct {
						Code string `json:"SECURITY_CODE"`
					}
				}
			}
			if recorder.Code != 200 || json.Unmarshal(recorder.Body.Bytes(), &result) != nil ||
				result.SourceID == "" || len(result.Result.Data) == 0 || result.Result.Data[0].Code != code {
				t.Fatalf("shared evidence not used for %s %s (status %d)", code, report, recorder.Code)
			}
			t.Log(code, report, result.SourceID, len(result.Result.Data))
		}
	}
}

func TestStockMarketResearchSignalsAreReadOnly(t *testing.T) {
	t.Setenv("RESEARCH_SHADOW_SOCKET", "/unused-in-test")
	t.Setenv("RESEARCH_ENABLE_SIGNALS", "1")
	previous := researchShadowHTTP
	t.Cleanup(func() { researchShadowHTTP = previous })
	expected := `{"snapshot_id":"test","security":{"security_id":"sh600036","signals":[{"order_enabled":false}]}}`
	researchShadowHTTP = &http.Client{Transport: researchTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/research/signals" || r.URL.Query().Get("symbol") != "sh600036" {
			t.Fatalf("unexpected signal source: %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(expected))}, nil
	})}
	recorder := httptest.NewRecorder()
	(&API{}).handleStockMarket(recorder, httptest.NewRequest(http.MethodGet, "/?research_symbol=sh600036", nil))
	if recorder.Code != 200 || recorder.Body.String() != expected || recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected response %d %q", recorder.Code, recorder.Body.String())
	}
}
