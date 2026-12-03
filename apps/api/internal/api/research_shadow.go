package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

var researchShadowHTTP = &http.Client{
	Timeout: 100 * time.Millisecond,
	Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", os.Getenv("RESEARCH_SHADOW_SOCKET"))
		},
	},
}

func pilotSecurity(symbol string) bool {
	return len(symbol) == 8 && marketQuotePath.MatchString("/q="+symbol)
}

func readResearchMarket(ctx context.Context, route string) []byte {
	return readResearchBody(ctx, route, 65536)
}

func readResearchBody(ctx context.Context, route string, limit int64) []byte {
	if os.Getenv("RESEARCH_SHADOW_SOCKET") == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost"+route, nil)
	if err != nil {
		return nil
	}
	resp, err := researchShadowHTTP.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(body)) > limit {
		return nil
	}
	return body
}

func tencentWireRows(body []byte) map[string]string {
	rows := make(map[string]string)
	for _, row := range strings.Split(string(body), ";") {
		row = strings.TrimSpace(row)
		prefix, _, ok := strings.Cut(row, "=\"")
		if id := strings.TrimPrefix(prefix, "v_"); ok && pilotSecurity(id) {
			rows[id] = row + ";"
		}
	}
	return rows
}

func readPilotQuotes(ctx context.Context, quotePath string) (map[string]string, []string) {
	batch := strings.Split(strings.TrimPrefix(quotePath, "/q="), ",")
	if os.Getenv("RESEARCH_PREFER_PILOT") != "1" {
		return nil, batch
	}
	for _, symbol := range batch {
		if !pilotSecurity(symbol) {
			return nil, batch
		}
	}
	body := readResearchMarket(ctx, "/v1/market/tencent-quotes?symbols="+strings.Join(batch, ",")+"&partial=1")
	shared := tencentWireRows(body)
	var missing []string
	for _, symbol := range batch {
		if shared[symbol] == "" {
			missing = append(missing, symbol)
		}
	}
	return shared, missing
}

func mergeTencentWireQuotes(path string, shared map[string]string, direct []byte) []byte {
	original := tencentWireRows(direct)
	var merged strings.Builder
	for _, symbol := range strings.Split(strings.TrimPrefix(path, "/q="), ",") {
		if row := shared[symbol]; row != "" {
			merged.WriteString(row + "\n")
		} else if row := original[symbol]; row != "" {
			merged.WriteString(row + "\n")
		}
	}
	return []byte(merged.String())
}
func readResearchDisclosures(ctx context.Context, target *url.URL) []byte {
	if os.Getenv("RESEARCH_PREFER_DISCLOSURES") != "1" ||
		target.Host != "datacenter-web.eastmoney.com" || target.Path != "/api/data/v1/get" {
		return nil
	}
	query := target.Query()
	report := query.Get("reportName")
	filter := query.Get("filter")
	if (report != "RPT_F10_FINANCE_MAINFINADATA" && report != "RPT_SHAREBONUS_DET") ||
		query.Get("columns") != "ALL" || query.Get("sortTypes") != "-1" || !marketSecurity.MatchString(filter) {
		return nil
	}
	code := strings.TrimSuffix(strings.TrimPrefix(filter, "(SECURITY_CODE=\""), "\")")
	size, sizeErr := strconv.Atoi(query.Get("pageSize"))
	page, pageErr := strconv.Atoi(query.Get("pageNumber"))
	if sizeErr != nil || pageErr != nil || size < 1 || size > 80 || page < 1 || page > 4 {
		return nil
	}
	params := url.Values{
		"code": {code}, "report": {report}, "sort": {query.Get("sortColumns")},
		"size": {strconv.Itoa(size)}, "page": {strconv.Itoa(page)},
	}
	return readResearchBody(ctx, "/v1/research/eastmoney?"+params.Encode(), 524288)
}

func readPilotDaily(ctx context.Context, target *url.URL) []byte {
	if os.Getenv("RESEARCH_PREFER_PILOT_DAILY") != "1" || target.Host != "web.ifzq.gtimg.cn" {
		return nil
	}
	fields := strings.Split(target.Query().Get("param"), ",")
	if (len(fields) != 5 && len(fields) != 6) ||
		!pilotSecurity(fields[0]) || fields[1] != "day" || fields[2] != "" || fields[3] != "" {
		return nil
	}
	count, err := strconv.Atoi(fields[4])
	if err != nil || count < 1 || count > 120 {
		return nil
	}
	adjustment := "raw"
	switch target.Path {
	case "/appstock/app/kline/kline":
		if len(fields) != 5 {
			return nil
		}
	case "/appstock/app/fqkline/get":
		if len(fields) != 6 || (fields[5] != "" && fields[5] != "qfq") {
			return nil
		}
		if fields[5] == "qfq" {
			adjustment = "qfq"
		}
	default:
		return nil
	}
	return readResearchMarket(ctx, "/v1/market/tencent-daily?symbol="+fields[0]+"&adjustment="+adjustment+"&count="+strconv.Itoa(count))
}

func compareResearchQuotes(ctx context.Context, path string, original []byte) {
	if os.Getenv("RESEARCH_SHADOW_SOCKET") == "" || !marketQuotePath.MatchString(path) {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost/v1/market/quotes", nil)
	if err != nil {
		return
	}
	resp, err := researchShadowHTTP.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var snapshot struct {
		ID     string `json:"snapshot_id"`
		Quotes []struct {
			ID         string `json:"security_id"`
			Price      string `json:"price"`
			ObservedAt string `json:"observed_at"`
		}
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&snapshot) != nil {
		return
	}
	for _, line := range strings.Split(string(original), ";") {
		left, value, ok := strings.Cut(strings.TrimSpace(line), "=\"")
		if !ok {
			continue
		}
		fields := strings.Split(strings.TrimSuffix(value, "\""), "~")
		if len(fields) <= 30 {
			continue
		}
		for _, quote := range snapshot.Quotes {
			if left != "v_"+quote.ID {
				continue
			}
			when, timeErr := time.Parse(time.RFC3339, quote.ObservedAt)
			originalPrice, originalErr := strconv.ParseFloat(fields[3], 64)
			commonPrice, commonErr := strconv.ParseFloat(quote.Price, 64)
			if timeErr != nil || originalErr != nil || commonErr != nil {
				continue
			}
			outcome := "different_time"
			if when.Format("20060102150405") == fields[30] {
				outcome = "price_mismatch"
				if originalPrice == commonPrice {
					outcome = "match"
				}
			}
			slog.Info("research_quote_shadow", "symbol", quote.ID, "snapshot", snapshot.ID, "outcome", outcome)
		}
	}
}

func (a *API) handleStockResearchSignals(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("research_symbol")
	if !pilotSecurity(symbol) {
		writeErr(w, http.StatusBadRequest, "invalid_research_symbol", "证券代码无效")
		return
	}
	if os.Getenv("RESEARCH_ENABLE_SIGNALS") == "1" {
		if body := readResearchMarket(r.Context(), "/v1/research/signals?symbol="+symbol); len(body) != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(body)
			return
		}
	}
	writeErr(w, http.StatusServiceUnavailable, "research_unavailable", "暂无共享研究证据")
}
