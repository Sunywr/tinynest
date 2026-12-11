package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/emmansun/gmsm/sm4"
)

type wealthQuote struct {
	Price  int64  `json:"price_micros"`
	Date   string `json:"date"`
	Source string `json:"source"`
}

var (
	wealthCode = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	fundCode   = regexp.MustCompile(`^[0-9]{6}$`)
	navDecimal = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,12})?$`)
)

func (a *API) handleWealthNAV(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("view") {
	case "pool":
		a.handleCmbWealthPool(w, r)
		return
	case "catalog":
		a.handleCmbWealthCatalog(w, r)
		return
	case "performance":
		a.handleCmbWealthPerformance(w, r)
		return
	}
	code := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("code")))
	institution := r.URL.Query().Get("institution")
	if !wealthCode.MatchString(code) ||
		(institution != "fund" && institution != "cmb" && institution != "bocomm" && institution != "other") ||
		(institution == "fund" && !fundCode.MatchString(code)) {
		writeErr(w, 400, "invalid_request", "请选择机构并填写有效的产品代码（公募基金为六位数字）")
		return
	}
	select {
	case marketSlots <- struct{}{}:
		defer func() { <-marketSlots }()
	default:
		writeErr(w, 503, "nav_busy", "净值查询繁忙，请稍后重试")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	quote, err := lookupWealthNAV(ctx, institution, code)
	switch {
	case err != nil:
		writeErr(w, 502, "nav_unavailable", "净值来源暂时不可用，请稍后重试")
	case quote == nil:
		writeErr(w, 404, "nav_not_found", "未找到该机构和代码的已公布净值")
	default:
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, quote)
	}
}

// Use the public sources and CMB distribution-platform fallback used by pfm.
func lookupWealthNAV(ctx context.Context, institution, code string) (*wealthQuote, error) {
	switch institution {
	case "fund":
		return fetchEastmoneyNAV(ctx, code)
	case "bocomm":
		quote, firstErr := fetchBocommNAV(ctx, code)
		if quote != nil {
			return quote, nil
		}
		quote, fallbackErr := fetchCmbNAV(ctx, code)
		if quote != nil {
			return quote, nil
		}
		return nil, errors.Join(firstErr, fallbackErr)
	default:
		return fetchCmbNAV(ctx, code)
	}
}

func fetchEastmoneyNAV(ctx context.Context, code string) (*wealthQuote, error) {
	endpoint := "https://api.fund.eastmoney.com/f10/lsjz?" + url.Values{
		"fundCode": {code}, "pageIndex": {"1"}, "pageSize": {"1"},
	}.Encode()
	var result struct {
		Data struct {
			Rows []struct {
				Price json.RawMessage `json:"DWJZ"`
				Date  string          `json:"FSRQ"`
			} `json:"LSJZList"`
		}
	}
	if err := readNAV(ctx, http.MethodGet, endpoint, "", "", "https://fund.eastmoney.com/", nil, &result); err != nil {
		return nil, err
	}
	for _, row := range result.Data.Rows {
		if quote := parseWealthQuote(row.Price, row.Date, "2006-01-02", "天天基金"); quote != nil {
			return quote, nil
		}
	}
	return nil, nil
}

func fetchBocommNAV(ctx context.Context, code string) (*wealthQuote, error) {
	const origin = "https://www.bocommwm.com"
	// code is restricted to ASCII product-code characters before dispatch.
	message := fmt.Sprintf(`{"REQ_HEAD":{"TRAN_PROCESS":"","TRAN_ID":""},"REQ_BODY":{"paramFlag":true,"pageStart":1,"pageEnd":15,"keyWord":%q,"product":"personal"}}`, code)
	body := url.Values{"REQ_MESSAGE": {message}}.Encode()
	var result struct {
		Body struct {
			Rows []struct {
				Code  string          `json:"c_fundcode"`
				Price json.RawMessage `json:"f_netvalue"`
				Date  string          `json:"d_cdate"`
			} `json:"result"`
		} `json:"RSP_BODY"`
	}
	headers := map[string]string{"Origin": origin, "X-Requested-With": "XMLHttpRequest"}
	if err := readNAV(ctx, http.MethodPost, origin+"/SITE/queryJylcProductInfo.do", body, "application/x-www-form-urlencoded", origin+"/BankCommSite/jylc/cn/Product.html", headers, &result); err != nil {
		return nil, err
	}
	var latest *wealthQuote
	for _, row := range result.Body.Rows {
		if !strings.EqualFold(row.Code, code) {
			continue
		}
		quote := parseWealthQuote(row.Price, row.Date, "20060102", "交银理财")
		if quote != nil && (latest == nil || quote.Date > latest.Date) {
			latest = quote
		}
	}
	return latest, nil
}

func fetchCmbNAV(ctx context.Context, code string) (*wealthQuote, error) {
	quotes, err := fetchCmbNAVHistory(ctx, code, 10)
	if err != nil || len(quotes) == 0 {
		return nil, err
	}
	latest := quotes[0]
	return &latest, nil
}

func fetchCmbNAVHistory(ctx context.Context, code string, pageSize int) ([]wealthQuote, error) {
	var product struct {
		ReturnCode string
		Body       []struct {
			IsSA, SaaCod, FunCod string
		}
	}
	if err := readCmbNAV(ctx, "/api/ProductInfo/getproductbyprdcode?prdCode="+url.QueryEscape(code), "", &product); err != nil {
		return nil, err
	}
	if product.ReturnCode != "SUC0000" {
		return nil, nil
	}
	saa, function, best := "D07", code, 0
	for _, row := range product.Body {
		if row.SaaCod == "" || row.FunCod == "" {
			continue
		}
		rank := 1
		if row.IsSA == "1" {
			rank = 2
			if row.SaaCod == "D07" {
				rank = 3
			}
		}
		if rank > best {
			saa, function, best = row.SaaCod, row.FunCod, rank
		}
	}
	body, err := json.Marshal(map[string]any{
		"saaCod": saa, "funCod": function, "pageIndex": 1, "pageSize": pageSize, "startDate": "", "endDate": "",
	})
	if err != nil {
		return nil, err
	}
	var result struct {
		ReturnCode string
		Body       struct {
			Data []struct {
				Price json.RawMessage `json:"znavVal"`
				Date  string          `json:"znavDat"`
			}
		}
	}
	if err := readCmbNAV(ctx, "/api/ProductValue/getSAValueByPageOrDate", string(body), &result); err != nil {
		return nil, err
	}
	if result.ReturnCode != "SUC0000" {
		return nil, nil
	}
	byDate := map[string]wealthQuote{}
	for _, row := range result.Body.Data {
		if quote := parseWealthQuote(row.Price, row.Date, "20060102", "招商银行理财平台"); quote != nil {
			byDate[quote.Date] = *quote
		}
	}
	quotes := make([]wealthQuote, 0, len(byDate))
	for _, q := range byDate {
		quotes = append(quotes, q)
	}
	sort.Slice(quotes, func(i, j int) bool {
		return quotes[i].Date > quotes[j].Date
	})
	return quotes, nil
}

type cmbWealthPerformance struct {
	Code            string `json:"code"`
	WeekReturnBP    *int   `json:"week_return_bp"`
	WeekDays        int    `json:"week_days,omitempty"`
	FromDate        string `json:"from_date,omitempty"`
	ToDate          string `json:"to_date,omitempty"`
	LatestNAVMicros int64  `json:"latest_nav_micros,omitempty"`
}

func computeCmbWeekReturn(code string, quotes []wealthQuote) cmbWealthPerformance {
	perf := cmbWealthPerformance{Code: code}
	if len(quotes) == 0 {
		return perf
	}
	latest := quotes[0]
	perf.ToDate = latest.Date
	perf.LatestNAVMicros = latest.Price
	latestDay, err := time.Parse(time.DateOnly, latest.Date)
	if err != nil {
		return perf
	}
	var base *wealthQuote
	baseDays := 0
	for i := 1; i < len(quotes); i++ {
		day, err := time.Parse(time.DateOnly, quotes[i].Date)
		if err != nil {
			continue
		}
		diff := int(latestDay.Sub(day).Hours() / 24)
		if diff >= 7 && diff <= 14 {
			q := quotes[i]
			base = &q
			baseDays = diff
			break
		}
	}
	if base == nil || base.Price <= 0 {
		return perf
	}
	// annual_bp = round((latest - base) / base * 365 / baseDays * 10000)
	num := new(big.Rat).SetInt64(latest.Price - base.Price)
	den := new(big.Rat).SetInt64(base.Price)
	rate := new(big.Rat).Quo(num, den)
	rate.Mul(rate, new(big.Rat).SetFrac64(365*10000, int64(baseDays)))
	if bp, err := json.Number(rate.FloatString(0)).Int64(); err == nil {
		v := int(bp)
		perf.WeekReturnBP = &v
		perf.WeekDays = baseDays
		perf.FromDate = base.Date
	}
	return perf
}

func (a *API) handleCmbWealthPerformance(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("code")))
	if !wealthCode.MatchString(code) {
		writeErr(w, 400, "invalid_request", "请提供有效的产品代码")
		return
	}
	select {
	case marketSlots <- struct{}{}:
		defer func() { <-marketSlots }()
	default:
		writeErr(w, 503, "nav_busy", "净值查询繁忙，请稍后重试")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	quotes, err := fetchCmbNAVHistory(ctx, code, 15)
	if err != nil {
		writeErr(w, 502, "nav_unavailable", "净值来源暂时不可用，请稍后重试")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, computeCmbWeekReturn(code, quotes))
}

func readCmbNAV(ctx context.Context, path, body string, dst any) error {
	const origin = "https://cfweb.paas.cmbchina.com"
	const appID = "LB50.22_CFWebUI"
	timespan := fmt.Sprint(time.Now().UnixMilli())
	// Public CFWeb application signature, using the same SM4/PKCS#7 scheme as pfm.
	block, err := sm4.NewCipher([]byte("9qwBGju73JAXid48"))
	if err != nil {
		return err
	}
	message := []byte(appID + "|" + timespan)
	padding := block.BlockSize() - len(message)%block.BlockSize()
	message = append(message, bytes.Repeat([]byte{byte(padding)}, padding)...)
	for i := 0; i < len(message); i += block.BlockSize() {
		block.Encrypt(message[i:], message[i:])
	}
	headers := map[string]string{
		"Origin": origin, "Appid": appID, "Timespan": timespan,
		"Signature": base64.StdEncoding.EncodeToString(message), "Accept-Language": "zh-CN,zh;q=0.9",
	}
	return readNAV(ctx, http.MethodPost, origin+path, body, "application/json;charset=UTF-8", origin+"/", headers, dst)
}

func readNAV(ctx context.Context, method, endpoint, body, contentType, referer string, headers map[string]string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
	req.Header.Set("Referer", referer)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/145.0.0.0 Safari/537.36")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	res, err := marketClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("NAV source returned HTTP %d", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(dst)
}

func parseWealthQuote(raw json.RawMessage, day, layout, source string) *wealthQuote {
	text := strings.TrimSpace(strings.Trim(string(raw), `"`))
	date, err := time.Parse(layout, day)
	if err != nil || !navDecimal.MatchString(text) {
		return nil
	}
	nav, ok := new(big.Rat).SetString(text)
	if !ok || nav.Sign() <= 0 {
		return nil
	}
	nav.Mul(nav, big.NewRat(1_000_000, 1))
	micros, err := json.Number(nav.FloatString(0)).Int64()
	if err != nil || micros <= 0 {
		return nil
	}
	return &wealthQuote{Price: micros, Date: date.Format("2006-01-02"), Source: source}
}
