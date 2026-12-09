package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"
)

const cmbPoolInterval = 6 * time.Hour
const cmbPoolRetry = 15 * time.Minute

type cmbWealthPool struct {
	mu       sync.RWMutex
	snapshot cmbPoolSnapshot
}

type cmbPoolSnapshot struct {
	Items     []cmbCatalogProduct `json:"items"`
	CheckedAt *time.Time          `json:"checked_at,omitempty"`
	Failed    bool                `json:"failed"`
}

func (a *API) StartCmbWealthPool(ctx context.Context) {
	go func() {
		for ctx.Err() == nil {
			scanCtx, cancel := context.WithTimeout(ctx, 6*time.Minute)
			items, scanned, err := scanCmbWealthPool(scanCtx, readCmbCatalogPage)
			cancel()
			if ctx.Err() != nil {
				return
			}
			a.cmbPool.record(items, time.Now().UTC(), err)
			delay := cmbPoolInterval
			if err != nil {
				delay = cmbPoolRetry
				slog.Warn("CMB wealth pool refresh failed", "error", err)
			} else {
				slog.Info("CMB wealth pool refreshed", "scanned", scanned, "candidates", len(items))
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
}

func (pool *cmbWealthPool) record(items []cmbCatalogProduct, now time.Time, err error) {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	if err != nil {
		pool.snapshot.Failed = true
		return
	}
	pool.snapshot = cmbPoolSnapshot{Items: items, CheckedAt: &now}
}

func (a *API) handleCmbWealthPool(w http.ResponseWriter) {
	a.cmbPool.mu.RLock()
	snapshot := a.cmbPool.snapshot
	a.cmbPool.mu.RUnlock()
	if snapshot.Items == nil {
		snapshot.Items = []cmbCatalogProduct{}
	}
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
				if item.matches(risk) {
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
