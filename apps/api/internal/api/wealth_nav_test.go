package api

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestWealthNAVSources(t *testing.T) {
	previous := marketClient
	t.Cleanup(func() { marketClient = previous })
	marketClient = &http.Client{Transport: researchTestTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/f10/lsjz":
			if r.Method != "GET" || r.URL.Query().Get("fundCode") != "000001" {
				t.Errorf("unexpected fund request: %s %v", r.Method, r.URL)
			}
			body = `{"Data":{"LSJZList":[{"DWJZ":"1.2345678","FSRQ":"2026-11-02"}]}}`
		case "/SITE/queryJylcProductInfo.do":
			body = `{"RSP_BODY":{"result":[{"c_fundcode":"OTHER","f_netvalue":"8","d_cdate":"20261103"}]}}`
		case "/api/ProductInfo/getproductbyprdcode":
			if r.Method != "POST" || r.Header.Get("Signature") == "" || r.URL.Query().Get("prdCode") != "P001" {
				t.Errorf("unexpected CMB request: %s %v", r.Method, r.URL)
			}
			body = `{"returnCode":"SUC0000","body":[{"isSA":"1","saaCod":"D07","funCod":"EXACT"}]}`
		case "/api/ProductValue/getSAValueByPageOrDate":
			raw, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(raw), `"funCod":"EXACT"`) {
				t.Errorf("unexpected product request body: %s", raw)
			}
			body = `{"returnCode":"SUC0000","body":{"data":[{"znavVal":1.05,"znavDat":"20261101"},{"znavVal":"1.06","znavDat":"20261102"}]}}`
		default:
			t.Errorf("unexpected source: %v", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	ts, c, database := newTestServerWithOptions(t, Options{})
	defer database.Close()
	defer ts.Close()
	const path = "/api/v1/investment-wealth-nav"
	if status, _ := c.do("GET", path+"?institution=fund&code=BAD", nil); status != 400 {
		t.Fatalf("invalid fund code status: %d", status)
	}
	for _, tc := range []struct {
		query, source string
		price         int64
	}{
		{"fund&code=000001", "天天基金", 1234568},
		{"bocomm&code=P001", "招商银行理财平台", 1060000},
	} {
		result := c.mustOK("GET", path+"?institution="+tc.query, nil)
		if number(result["price_micros"]) != tc.price || result["date"] != "2026-11-02" || result["source"] != tc.source {
			t.Fatalf("lookup %s: %+v", tc.query, result)
		}
	}
}

func TestCmbWeekReturnComputation(t *testing.T) {
	quotes := []wealthQuote{
		{Date: "2026-12-10", Price: 1039800},
		{Date: "2026-12-09", Price: 1039800},
		{Date: "2026-12-03", Price: 1039600},
		{Date: "2026-11-30", Price: 1039500},
	}
	perf := computeCmbWeekReturn("GY040221", quotes)
	if perf.WeekReturnBP == nil || *perf.WeekReturnBP != 100 || perf.WeekDays != 7 || perf.FromDate != "2026-12-03" || perf.ToDate != "2026-12-10" {
		t.Fatalf("unexpected week performance: %+v", perf)
	}
	short := computeCmbWeekReturn("NEW01", quotes[:2])
	if short.WeekReturnBP != nil || short.ToDate != "2026-12-10" {
		t.Fatalf("expected nil week return when <7 days history, got %+v", short)
	}
}
