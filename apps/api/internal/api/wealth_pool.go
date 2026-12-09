package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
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
		matched = append(matched, item)
	}
	sort.SliceStable(matched, func(i, j int) bool {
		left, right := matched[i].HoldDays, matched[j].HoldDays
		if left == nil {
			return false
		}
		return right == nil || *left < *right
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
