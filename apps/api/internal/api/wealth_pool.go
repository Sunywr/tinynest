package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const cmbPoolInterval = 6 * time.Hour
const cmbPoolRetry = 15 * time.Minute

type cmbWealthPool struct {
	mu         sync.RWMutex
	snapshot   cmbPoolSnapshot
	wake       chan struct{}
	lastManual time.Time
}

type cmbPoolSnapshot struct {
	Items     []cmbCatalogProduct `json:"items"`
	CheckedAt *time.Time          `json:"checked_at,omitempty"`
	Running   bool                `json:"running"`
	Failed    bool                `json:"failed"`
}

func (a *API) StartCmbWealthPool(ctx context.Context) {
	pool := &a.cmbPool
	pool.mu.Lock()
	if pool.wake != nil {
		pool.mu.Unlock()
		return
	}
	pool.wake = make(chan struct{}, 1)
	pool.snapshot.Running = true
	wake := pool.wake
	pool.mu.Unlock()
	go func() {
		for ctx.Err() == nil {
			scanCtx, cancel := context.WithTimeout(ctx, 6*time.Minute)
			items, scanned, err := scanCmbWealthPool(scanCtx, readCmbCatalogPage)
			cancel()
			if ctx.Err() != nil {
				return
			}
			pool.record(items, time.Now().UTC(), err)
			delay := cmbPoolInterval
			if err != nil {
				delay = cmbPoolRetry
				slog.Warn("CMB wealth pool refresh failed", "error", err)
			} else {
				slog.Info("CMB wealth pool refreshed", "scanned", scanned, "eligible_catalog", len(items))
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-wake:
				timer.Stop()
			case <-timer.C:
			}
			pool.mu.Lock()
			select {
			case <-wake:
			default:
			}
			pool.snapshot.Running = true
			pool.mu.Unlock()
		}
	}()
}

func (pool *cmbWealthPool) record(items []cmbCatalogProduct, now time.Time, err error) {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	pool.snapshot.Running = false
	if err != nil {
		pool.snapshot.Failed = true
		return
	}
	pool.snapshot = cmbPoolSnapshot{Items: items, CheckedAt: &now}
}

func (a *API) handleCmbWealthScan(w http.ResponseWriter, _ *http.Request) {
	pool := &a.cmbPool
	pool.mu.Lock()
	defer pool.mu.Unlock()
	now := time.Now()
	switch {
	case pool.wake == nil:
		writeErr(w, http.StatusServiceUnavailable, "scan_unavailable", "扫描服务暂未启动")
	case pool.snapshot.Running:
		writeErr(w, http.StatusConflict, "scan_running", "正在扫描，请等待本次扫描完成")
	case now.Sub(pool.lastManual) < time.Minute:
		writeErr(w, http.StatusTooManyRequests, "scan_cooldown", "请间隔至少一分钟再手动扫描")
	default:
		pool.lastManual = now
		pool.snapshot.Running = true
		pool.wake <- struct{}{}
		writeJSON(w, http.StatusAccepted, map[string]bool{"running": true})
	}
}

type cmbPoolFilters struct {
	risk                                          string
	basisMin, basisMax, holdMax, yearMin, yearMax *int
}

func parseCmbPoolFilters(q url.Values) (cmbPoolFilters, error) {
	filters := cmbPoolFilters{risk: q.Get("risk")}
	if filters.risk != "" && filters.risk != "R1" && filters.risk != "R2" {
		return filters, fmt.Errorf("invalid risk")
	}
	for _, spec := range []struct {
		key      string
		dest     **int
		fallback string
		min, max int
	}{
		{"basis_min_bp", &filters.basisMin, "250", 0, 10000},
		{"basis_max_bp", &filters.basisMax, "400", 0, 10000},
		{"hold_max_days", &filters.holdMax, "", 0, 9999},
		{"year_min_bp", &filters.yearMin, "", -10000, 100000},
		{"year_max_bp", &filters.yearMax, "", -10000, 100000},
	} {
		value := spec.fallback
		if q.Has(spec.key) {
			value = q.Get(spec.key)
		}
		if value == "" {
			continue
		}
		n, err := strconv.Atoi(value)
		if err != nil || n < spec.min || n > spec.max {
			return filters, fmt.Errorf("invalid %s", spec.key)
		}
		*spec.dest = &n
	}
	if (filters.basisMin != nil && filters.basisMax != nil && *filters.basisMin > *filters.basisMax) ||
		(filters.yearMin != nil && filters.yearMax != nil && *filters.yearMin > *filters.yearMax) {
		return filters, fmt.Errorf("inverted filter range")
	}
	return filters, nil
}

func scoreCmbWealthProduct(item cmbCatalogProduct) (int, string, cmbWealthScoreParts, string) {
	var parts cmbWealthScoreParts

	// 1. 实际收益表现（0–35 分）：优先认可已披露且处于稳健区间的近一年年化
	if item.YearReturnBP == nil {
		parts.Return = 15
	} else {
		bp := *item.YearReturnBP
		switch {
		case bp < 0:
			parts.Return = 0
		case bp < 150:
			parts.Return = 10
		case bp < 200:
			parts.Return = 16
		case bp < 250:
			parts.Return = 22
		case bp < 300:
			parts.Return = 28
		case bp < 350:
			parts.Return = 32
		case bp <= 600:
			parts.Return = 35
		default:
			parts.Return = 26
		}
	}

	// 2. 业绩比较基准（0–20 分）：取固定数值区间中值，过宽区间适度扣减
	if lower, upper, ok := fixedCmbBasisRange(item.Basis); ok {
		mid := (lower + upper) / 2
		switch {
		case mid < 180:
			parts.Basis = 6
		case mid < 220:
			parts.Basis = 10
		case mid < 260:
			parts.Basis = 14
		case mid < 300:
			parts.Basis = 17
		case mid <= 400:
			parts.Basis = 20
		default:
			parts.Basis = 14
		}
		if upper-lower > 150 && parts.Basis > 2 {
			parts.Basis -= 2
		}
	} else {
		parts.Basis = 8
	}

	// 3. 风险等级（0–20 分）：低风险优先
	switch item.Risk {
	case "R1":
		parts.Risk = 20
	case "R2":
		parts.Risk = 15
	}

	// 4. 流动性 / 最短持有期（0–20 分）：期限越短分越高，未标注给中性分
	if item.HoldDays == nil {
		parts.Liquidity = 10
	} else {
		days := *item.HoldDays
		switch {
		case days <= 7:
			parts.Liquidity = 20
		case days <= 14:
			parts.Liquidity = 17
		case days <= 30:
			parts.Liquidity = 14
		case days <= 90:
			parts.Liquidity = 10
		case days <= 180:
			parts.Liquidity = 6
		default:
			parts.Liquidity = 3
		}
	}

	// 5. 起购门槛（1–5 分）：低门槛更友好
	parts.Threshold = 1
	if minAmt, err := strconv.ParseFloat(strings.TrimSpace(item.Minimum), 64); err == nil && minAmt >= 0 {
		switch {
		case minAmt <= 100:
			parts.Threshold = 5
		case minAmt <= 1000:
			parts.Threshold = 4
		case minAmt <= 10000:
			parts.Threshold = 2
		}
	}

	total := parts.Return + parts.Basis + parts.Risk + parts.Liquidity + parts.Threshold
	if item.YearReturnBP != nil && *item.YearReturnBP < 0 {
		return total, "谨慎", parts, "近一年年化为负，建议谨慎"
	}
	switch {
	case total >= 80:
		return total, "强烈推荐", parts, "收益、风险与流动性综合占优"
	case total >= 68:
		return total, "推荐", parts, "综合表现均衡，适合稳健配置"
	case total >= 55:
		return total, "备选", parts, "部分维度偏弱或数据未完整披露"
	default:
		return total, "谨慎", parts, "综合性价比偏低，建议对比其他产品"
	}
}

func filterCmbPool(items []cmbCatalogProduct, filters cmbPoolFilters) []cmbCatalogProduct {
	matched := []cmbCatalogProduct{}
	for _, item := range items {
		if filters.risk != "" && item.Risk != filters.risk {
			continue
		}
		if filters.basisMin != nil || filters.basisMax != nil {
			lower, upper, ok := fixedCmbBasisRange(item.Basis)
			if !ok || (filters.basisMin != nil && lower < *filters.basisMin) || (filters.basisMax != nil && upper > *filters.basisMax) {
				continue
			}
		}
		if filters.holdMax != nil && (item.HoldDays == nil || *item.HoldDays > *filters.holdMax) {
			continue
		}
		if (filters.yearMin != nil || filters.yearMax != nil) &&
			(item.YearReturnBP == nil || (filters.yearMin != nil && *item.YearReturnBP < *filters.yearMin) ||
				(filters.yearMax != nil && *item.YearReturnBP > *filters.yearMax)) {
			continue
		}
		score, rec, parts, note := scoreCmbWealthProduct(item)
		item.Score = score
		item.Recommendation = rec
		item.ScoreBreakdown = &parts
		item.ScoreNote = note
		matched = append(matched, item)
	}
	sort.SliceStable(matched, func(i, j int) bool {
		a, b := matched[i], matched[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if (a.YearReturnBP != nil) != (b.YearReturnBP != nil) {
			return a.YearReturnBP != nil
		}
		if a.YearReturnBP != nil && *a.YearReturnBP != *b.YearReturnBP {
			return *a.YearReturnBP > *b.YearReturnBP
		}
		if (a.HoldDays != nil) != (b.HoldDays != nil) {
			return a.HoldDays != nil
		}
		if a.HoldDays != nil && *a.HoldDays != *b.HoldDays {
			return *a.HoldDays < *b.HoldDays
		}
		if a.Risk != b.Risk {
			return a.Risk < b.Risk
		}
		return a.Code < b.Code
	})
	return matched
}

func (a *API) handleCmbWealthPool(w http.ResponseWriter, r *http.Request) {
	filters, err := parseCmbPoolFilters(r.URL.Query())
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_pool_filters", "请检查筛选区间与持有天数")
		return
	}
	a.cmbPool.mu.RLock()
	snapshot := a.cmbPool.snapshot
	a.cmbPool.mu.RUnlock()
	snapshot.Items = filterCmbPool(snapshot.Items, filters)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, snapshot)
}

func scanCmbWealthPool(ctx context.Context, fetch func(context.Context, string, string, int) (cmbCatalogPage, error)) ([]cmbCatalogProduct, int, error) {
	items := []cmbCatalogProduct{}
	scanned := 0
	seen := make(map[string]struct{})
	for _, risk := range []string{"R1", "R2"} {
		total := 0
		for page := 1; ; page++ {
			data, err := fetch(ctx, "", risk, page)
			if err != nil {
				return nil, 0, fmt.Errorf("risk %s page %d: %w", risk, page, err)
			}
			if page == 1 {
				total = data.Total
			}
			expected := min(cmbCatalogPageSize, total-(page-1)*cmbCatalogPageSize)
			if total < 0 || total > 100*cmbCatalogPageSize || data.Total != total || len(data.Products) != expected {
				return nil, 0, fmt.Errorf("incomplete CMB catalog for %s on page %d", risk, page)
			}
			for _, item := range data.Products {
				key := risk + ":" + item.Code
				if _, exists := seen[key]; item.Code == "" || exists {
					return nil, 0, fmt.Errorf("unstable CMB catalog codes for %s on page %d", risk, page)
				}
				seen[key] = struct{}{}
				if item.eligible(risk) {
					items = append(items, item)
				}
			}
			scanned += len(data.Products)
			if page*cmbCatalogPageSize >= total {
				break
			}
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Risk == items[j].Risk {
			return items[i].Code < items[j].Code
		}
		return items[i].Risk < items[j].Risk
	})
	return items, scanned, nil
}
