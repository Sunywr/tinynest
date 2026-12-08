package api

import (
	"net/http"
	"net/url"
	"testing"
	"time"
)

func TestStockMarketSourceAllowlist(t *testing.T) {
	for _, source := range []string{
		"https://qt.gtimg.cn/q=sh000001,sz399001,sz399006",
		"https://fundf10.eastmoney.com/fhsp_510300.html",
		"https://quotes.sina.cn/cn/api/jsonp_v2.php/var%20kline=/CN_MarketDataService.getKLineData?symbol=sh600900&scale=240&ma=no&datalen=75",
		"https://datacenter-web.eastmoney.com/api/data/v1/get?reportName=RPT_SHAREBONUS_DET&columns=ALL&filter=%28SECURITY_CODE%3D%22600900%22%29&sortColumns=EX_DIVIDEND_DATE&sortTypes=-1&pageSize=80&pageNumber=1&source=WEB&client=WEB",
		"https://ec.europa.eu/commission/presscorner/api/rss?language=en",
		"https://searchapi.eastmoney.com/api/suggest/get?input=%E9%95%BF%E6%B1%9F%E7%94%B5%E5%8A%9B&type=14&token=D43BF722C8E33BDC906FB84D85E326E8&count=5",
		"https://searchapi.eastmoney.com/api/suggest/get?input=600900&type=14&token=D43BF722C8E33BDC906FB84D85E326E8&count=10",
	} {
		if _, _, ok := allowedMarketURL(source); !ok {
			t.Errorf("rejected configured market source %s", source)
		}
	}
	for _, source := range []string{
		"http://qt.gtimg.cn/q=sh000001",
		"https://qt.gtimg.cn.example.org/q=sh000001",
		"https://qt.gtimg.cn:443/q=sh000001",
		"https://user@qt.gtimg.cn/q=sh000001",
		"https://qt.gtimg.cn/q=sh000001?redirect=http%3A%2F%2F127.0.0.1",
		"https://qt.gtimg.cn/q=sh000001%2F..%2F",
		"https://qt.gtimg.cn/q=sh000001#tag",
		"https://ec.europa.eu/commission/presscorner/api/rss?language=en&language=fr",
		"https://www.miit.gov.cn/other/path",
		"https://searchapi.eastmoney.com/api/suggest/get?input=600900&type=14&token=wrong&count=5",
		"https://searchapi.eastmoney.com/api/suggest/get?input=600900&type=13&token=D43BF722C8E33BDC906FB84D85E326E8&count=5",
		"https://searchapi.eastmoney.com/api/suggest/get?input=600900&type=14&token=D43BF722C8E33BDC906FB84D85E326E8&count=11",
		"https://searchapi.eastmoney.com/api/suggest/get?input=600900%20OR%201%3D1&type=14&token=D43BF722C8E33BDC906FB84D85E326E8&count=5",
	} {
		if _, _, ok := allowedMarketURL(source); ok {
			t.Errorf("accepted unconfigured market source %s", source)
		}
	}
}

func TestStockMarketUniverseRequest(t *testing.T) {
	const endpoint = "https://datacenter-web.eastmoney.com/api/data/v1/get?"
	for _, tc := range []struct {
		filter, sort, size, page string
		want                     bool
	}{
		{"(TRADE_DATE>='2026-11-21')", "TRADE_DATE", "1", "1", true},
		{"(TRADE_DATE='2026-11-30')", "SECURITY_CODE", "500", "12", true},
		{"(TRADE_DATE='2026-11-30')", "SECURITY_CODE", "500", "31", false},
		{"(TRADE_DATE='2026-11-30')", "SECURITY_CODE", "501", "1", false},
	} {
		query := url.Values{
			"reportName": {"RPT_VALUEANALYSIS_DET"}, "columns": {"SECURITY_CODE,TRADE_DATE"},
			"filter": {tc.filter}, "sortColumns": {tc.sort}, "sortTypes": {"-1"},
			"pageSize": {tc.size}, "pageNumber": {tc.page}, "source": {"WEB"}, "client": {"WEB"},
		}
		if _, _, ok := allowedMarketURL(endpoint + query.Encode()); ok != tc.want {
			t.Errorf("allowlist result for %s page %s = %v, want %v", tc.filter, tc.page, ok, tc.want)
		}
	}
}

func TestStockMarketLongTermReports(t *testing.T) {
	const endpoint = "https://datacenter-web.eastmoney.com/api/data/v1/get?"
	for _, tc := range []struct {
		report, columns, sort, size, page string
		want                              bool
	}{
		{"RPT_F10_FINANCE_MAINFINADATA", "ALL", "REPORT_DATE", "48", "1", true},
		{"RPT_F10_ORG_BASICINFO", "ALL", "LISTING_DATE", "1", "1", true},
		{"RPT_VALUEANALYSIS_DET", "SECURITY_CODE,TRADE_DATE,PE_TTM,PB_MRQ", "TRADE_DATE", "200", "5", true},
		{"RPT_VALUEANALYSIS_DET", "SECURITY_CODE,TRADE_DATE,PE_TTM,PB_MRQ", "TRADE_DATE", "200", "6", false},
	} {
		query := url.Values{
			"reportName": {tc.report}, "columns": {tc.columns}, "filter": {`(SECURITY_CODE="600036")`},
			"sortColumns": {tc.sort}, "sortTypes": {"-1"}, "pageSize": {tc.size}, "pageNumber": {tc.page},
			"source": {"WEB"}, "client": {"WEB"},
		}
		if _, _, ok := allowedMarketURL(endpoint + query.Encode()); ok != tc.want {
			t.Errorf("%s page %s allowed = %v, want %v", tc.report, tc.page, ok, tc.want)
		}
	}
}

func TestStockMarketRequiresSessionAndRejectsUnknownSource(t *testing.T) {
	ts, client, database := newTestServer(t)
	defer database.Close()
	defer ts.Close()
	path := "/api/v1/stock-market?source=" + url.QueryEscape("https://example.org/")
	response, err := ts.Client().Get(ts.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous request returned %d", response.StatusCode)
	}
	if code, _ := client.do(http.MethodGet, path, nil); code != http.StatusBadRequest {
		t.Fatalf("unknown market URL returned %d", code)
	}
}

func TestStockMarketCacheTTL(t *testing.T) {
	a := New(nil)
	key := "https://qt.gtimg.cn/q=sh600900"
	a.setMarketCache(key, []byte("v_sh600900=\"1~600900~10.00\";"), 5*time.Second)
	got, ok := a.getMarketCache(key)
	if !ok || string(got) != "v_sh600900=\"1~600900~10.00\";" {
		t.Fatalf("cache hit = %v %q", ok, got)
	}
	a.setMarketCache(key, []byte("stale"), -time.Second)
	if _, ok := a.getMarketCache(key); ok {
		t.Fatal("expired cache entry returned")
	}
}
