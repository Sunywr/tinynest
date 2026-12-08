package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type marketSource struct {
	referer string
	queries string
}

var marketSources = map[string]marketSource{
	"https://push2.eastmoney.com/api/qt/ulist.np/get":                                           {"https://quote.eastmoney.com/", "fltt invt secids fields ut"},
	"https://push2his.eastmoney.com/api/qt/stock/kline/get":                                     {"https://quote.eastmoney.com/", "secid klt fqt beg end lmt fields1 fields2 ut"},
	"https://datacenter-web.eastmoney.com/api/data/v1/get":                                      {"https://quote.eastmoney.com/", "reportName columns filter sortColumns sortTypes pageSize pageNumber source client"},
	"https://searchapi.eastmoney.com/api/suggest/get":                                           {"https://quote.eastmoney.com/", "input type token count"},
	"https://web.ifzq.gtimg.cn/appstock/app/kline/kline":                                        {"https://gu.qq.com/", "param"},
	"https://web.ifzq.gtimg.cn/appstock/app/fqkline/get":                                        {"https://gu.qq.com/", "param"},
	"https://quotes.sina.cn/cn/api/jsonp_v2.php/var%20kline=/CN_MarketDataService.getKLineData": {"https://finance.sina.com.cn/", "symbol scale ma datalen"},
	"https://www.csindex.com.cn/csindex-home/perf/index-perf":                                   {"https://www.csindex.com.cn/", "indexCode startDate endDate"},
	"https://www.gov.cn/zhengce/zuixin/":                                                        {},
	"https://www.ndrc.gov.cn/xwdt/xwfb/wap_index.html":                                          {},
	"https://www.ndrc.gov.cn/xxgk/jd/jd/":                                                       {},
	"https://www.miit.gov.cn/":                                                                  {},
	"https://www.nea.gov.cn/":                                                                   {},
	"https://www.mofcom.gov.cn/zcfb/":                                                           {},
	"https://www.federalreserve.gov/feeds/press_all.xml":                                        {},
	"https://ec.europa.eu/commission/presscorner/api/rss":                                       {"", "language"},
	"https://www.eia.gov/rss/todayinenergy.xml":                                                 {},
}

var (
	marketQuotePath     = regexp.MustCompile(`^/q=(?:(?:sh|sz)[0-9]{6},){0,49}(?:sh|sz)[0-9]{6}$`)
	marketFundPath      = regexp.MustCompile(`^/fhsp_[0-9]{6}\.html$`)
	marketValue         = regexp.MustCompile(`^[a-zA-Z0-9_,.()="<>=-]{1,550}$`)
	marketReports       = regexp.MustCompile(`^RPT_(SHAREBONUS_DET|LICO_FN_CPD|F10_FINANCE_MAINFINADATA|F10_ORG_BASICINFO)$`)
	marketSecurity      = regexp.MustCompile(`^\(SECURITY_CODE="[0-9]{6}"\)$`)
	marketFilter        = regexp.MustCompile(`^\(SECURITY_CODE="[0-9]{6}"\)$|^\(EX_DIVIDEND_DATE>="[0-9-]{10}"\)\(EX_DIVIDEND_DATE<="[0-9-]{10}"\)$`)
	marketUniverseDate  = regexp.MustCompile(`^\(TRADE_DATE='[0-9]{4}-[0-9]{2}-[0-9]{2}'\)$`)
	marketUniverseSince = regexp.MustCompile(`^\(TRADE_DATE>='[0-9]{4}-[0-9]{2}-[0-9]{2}'\)$`)
	marketUniversePage  = regexp.MustCompile(`^(?:[1-9]|[12][0-9]|30)$`)
	marketPage          = regexp.MustCompile(`^(?:[1-9][0-9]?|1[0-9]{2}|200)$`)
	marketSuggestInput  = regexp.MustCompile(`^[\p{Han}A-Za-z0-9.*_-]{1,20}$`)
	marketSuggestCount  = regexp.MustCompile(`^(?:[1-9]|10)$`)
	marketSuggestToken  = "D43BF722C8E33BDC906FB84D85E326E8"
	marketSlots = make(chan struct{}, 32)
	marketClient = &http.Client{
		Timeout: 12 * time.Second,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			MaxIdleConns:          64,
			MaxIdleConnsPerHost:   24,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
)

type marketCacheEntry struct {
	body      []byte
	expiresAt time.Time
}

const maxMarketCacheEntries = 256

func (a *API) getMarketCache(key string) ([]byte, bool) {
	if a.marketCache == nil {
		return nil, false
	}
	now := time.Now()
	a.marketCacheMu.RLock()
	entry, ok := a.marketCache[key]
	a.marketCacheMu.RUnlock()
	if !ok || !entry.expiresAt.After(now) {
		return nil, false
	}
	return entry.body, true
}

func (a *API) setMarketCache(key string, body []byte, ttl time.Duration) {
	if a.marketCache == nil || len(body) == 0 || len(body) > 512<<10 {
		return
	}
	a.marketCacheMu.Lock()
	defer a.marketCacheMu.Unlock()
	if ttl <= 0 {
		delete(a.marketCache, key)
		return
	}
	if len(a.marketCache) >= maxMarketCacheEntries {
		now := time.Now()
		for k, v := range a.marketCache {
			if !v.expiresAt.After(now) {
				delete(a.marketCache, k)
			}
		}
		if len(a.marketCache) >= maxMarketCacheEntries {
			for k := range a.marketCache {
				delete(a.marketCache, k)
				break
			}
		}
	}
	copied := make([]byte, len(body))
	copy(copied, body)
	a.marketCache[key] = marketCacheEntry{body: copied, expiresAt: time.Now().Add(ttl)}
}

func marketCacheTTL(target *url.URL) time.Duration {
	switch target.Host {
	case "qt.gtimg.cn", "push2.eastmoney.com":
		return 5 * time.Second
	default:
		return 3 * time.Minute
	}
}

func allowedMarketURL(raw string) (*url.URL, marketSource, bool) {
	if len(raw) > 1000 {
		return nil, marketSource{}, false
	}
	target, err := url.Parse(raw)
	if err != nil || target.Scheme != "https" || target.User != nil || target.Fragment != "" {
		return nil, marketSource{}, false
	}
	source, ok := marketSources["https://"+target.Host+target.EscapedPath()]
	switch {
	case target.Host == "qt.gtimg.cn" && marketQuotePath.MatchString(target.EscapedPath()):
		source, ok = marketSource{referer: "https://gu.qq.com/"}, true
	case target.Host == "fundf10.eastmoney.com" && marketFundPath.MatchString(target.EscapedPath()):
		ok = true
	}
	query, err := url.ParseQuery(target.RawQuery)
	if !ok || err != nil || len(query) != len(strings.Fields(source.queries)) {
		return nil, marketSource{}, false
	}
	for _, key := range strings.Fields(source.queries) {
		values := query[key]
		if len(values) != 1 {
			return nil, marketSource{}, false
		}
		if target.Host == "datacenter-web.eastmoney.com" && query.Get("reportName") == "RPT_VALUEANALYSIS_DET" && key == "filter" {
			continue // Checked against the report-specific date grammar below.
		}
		if target.Host == "searchapi.eastmoney.com" && key == "input" {
			continue // Chinese security names are checked by marketSuggestInput below.
		}
		if !marketValue.MatchString(values[0]) {
			return nil, marketSource{}, false
		}
	}
	if target.Host == "searchapi.eastmoney.com" {
		if query.Get("type") != "14" || query.Get("token") != marketSuggestToken ||
			!marketSuggestCount.MatchString(query.Get("count")) || !marketSuggestInput.MatchString(query.Get("input")) {
			return nil, marketSource{}, false
		}
	}
	if target.Host == "datacenter-web.eastmoney.com" {
		report := query.Get("reportName")
		if report == "RPT_VALUEANALYSIS_DET" {
			filter := query.Get("filter")
			latest := marketUniverseSince.MatchString(filter) && query.Get("sortColumns") == "TRADE_DATE" &&
				query.Get("pageSize") == "1" && query.Get("pageNumber") == "1"
			paged := marketUniverseDate.MatchString(filter) && query.Get("sortColumns") == "SECURITY_CODE" &&
				query.Get("pageSize") == "500" && marketUniversePage.MatchString(query.Get("pageNumber"))
			history := marketSecurity.MatchString(filter) && query.Get("sortColumns") == "TRADE_DATE" &&
				query.Get("pageSize") == "200" && strings.Contains("12345", query.Get("pageNumber")) && len(query.Get("pageNumber")) == 1 &&
				query.Get("columns") == "SECURITY_CODE,TRADE_DATE,PE_TTM,PB_MRQ"
			universe := query.Get("columns") == "SECURITY_CODE,TRADE_DATE" && (latest || paged)
			if query.Get("sortTypes") != "-1" || (!history && !universe) {
				return nil, marketSource{}, false
			}
		} else if (report == "RPT_F10_FINANCE_MAINFINADATA" || report == "RPT_F10_ORG_BASICINFO") && !marketSecurity.MatchString(query.Get("filter")) {
			return nil, marketSource{}, false
		} else if !marketReports.MatchString(report) || !marketFilter.MatchString(query.Get("filter")) ||
			!marketPage.MatchString(query.Get("pageSize")) || !marketPage.MatchString(query.Get("pageNumber")) {
			return nil, marketSource{}, false
		}
	}
	return target, source, true
}

func (a *API) handleStockMarket(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("research_symbol") {
		a.handleStockResearchSignals(w, r)
		return
	}
	target, source, ok := allowedMarketURL(r.URL.Query().Get("source"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid_market_source", "行情来源无效")
		return
	}
	cacheKey := target.String()
	if cached, hit := a.getMarketCache(cacheKey); hit {
		writeStockMarketResponse(w, cached)
		return
	}
	select {
	case marketSlots <- struct{}{}:
		defer func() { <-marketSlots }()
	default:
		writeErr(w, http.StatusTooManyRequests, "market_busy", "行情请求繁忙，请稍后重试")
		return
	}
	quotePath := target.Path
	var pilotRows map[string]string
	if target.Host == "qt.gtimg.cn" {
		shared, missing := readPilotQuotes(r.Context(), quotePath)
		if len(shared) != 0 {
			if len(missing) == 0 {
				slog.Info("research_quote_pilot", "source", "shared", "count", len(shared), "upstream_count", 0)
				writeStockMarketResponse(w, mergeTencentWireQuotes(quotePath, shared, nil))
				return
			}
			pilotRows = shared
			target.Path = "/q=" + strings.Join(missing, ",")
			target.RawPath = ""
		}
	}
	if body := readResearchDisclosures(r.Context(), target); len(body) != 0 {
		slog.Info("research_disclosure_read", "source", "shared", "report", target.Query().Get("reportName"))
		writeStockMarketResponse(w, body)
		return
	}
	if body := readPilotDaily(r.Context(), target); len(body) != 0 {
		slog.Info("research_daily_pilot", "source", "shared", "provider", "tencent")
		writeStockMarketResponse(w, body)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target.String(), nil)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_market_source", "行情来源无效")
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Accept", "application/json,text/html,application/xml,application/rss+xml,*/*")
	if source.referer != "" {
		req.Header.Set("Referer", source.referer)
	}
	response, err := marketClient.Do(req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "market_unavailable", "行情来源暂不可用")
		return
	}
	defer response.Body.Close()
	const maxBody = 2 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	if response.StatusCode != http.StatusOK || err != nil || len(body) > maxBody {
		writeErr(w, http.StatusBadGateway, "market_unavailable", "行情来源暂不可用")
		return
	}
	if target.Host == "qt.gtimg.cn" {
		compareResearchQuotes(r.Context(), target.Path, body)
		if len(pilotRows) != 0 {
			slog.Info("research_quote_pilot", "source", "shared", "count", len(pilotRows), "upstream_count", len(strings.Split(strings.TrimPrefix(target.Path, "/q="), ",")))
			body = mergeTencentWireQuotes(quotePath, pilotRows, body)
		}
	}
	a.setMarketCache(cacheKey, body, marketCacheTTL(target))
	writeStockMarketResponse(w, body)
}

func writeStockMarketResponse(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}
