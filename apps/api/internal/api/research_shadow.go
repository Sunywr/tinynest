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
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(body) > 65536 {
		return nil
	}
	return body
}

func readPilotQuotes(ctx context.Context, quotePath string) []byte {
	if os.Getenv("RESEARCH_PREFER_PILOT") != "1" {
		return nil
	}
	symbols := strings.TrimPrefix(quotePath, "/q=")
	batch := strings.Split(symbols, ",")
	if len(batch) > 6 {
		return nil
	}
	for _, symbol := range batch {
		if !pilotSecurity(symbol) {
			return nil
		}
	}
	return readResearchMarket(ctx, "/v1/market/tencent-quotes?symbols="+symbols)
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
