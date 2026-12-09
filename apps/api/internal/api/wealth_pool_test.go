package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestCmbWealthPoolCompletePages(t *testing.T) {
	product := cmbCatalogProduct{Code: "R1-02", Risk: "R1", Currency: "10", Public: "A", Status: 1, Basis: "2.50%–4.00%"}
	first := make([]cmbCatalogProduct, cmbCatalogPageSize)
	for i := range first {
		first[i] = cmbCatalogProduct{Code: fmt.Sprintf("OLD-%d", i), Risk: "R1", Currency: "10", Public: "A", Status: 1, Basis: "2.40%–4.00%"}
	}
	fetch := func(_ context.Context, keyword, risk string, page int) (cmbCatalogPage, error) {
		if keyword != "" {
			t.Fatal("background scan must cover the full catalog")
		}
		switch {
		case risk == "R1" && page == 1:
			return cmbCatalogPage{51, first}, nil
		case risk == "R1" && page == 2:
			return cmbCatalogPage{51, []cmbCatalogProduct{product}}, nil
		case risk == "R2" && page == 1:
			other := product
			other.Code, other.Risk = "R2-01", "R2"
			return cmbCatalogPage{1, []cmbCatalogProduct{other}}, nil
		default:
			t.Fatalf("unexpected request %s page %d", risk, page)
			return cmbCatalogPage{}, nil
		}
	}
	all, checked, err := scanCmbWealthPool(context.Background(), fetch)
	filters, _ := parseCmbPoolFilters(nil)
	items := filterCmbPool(all, filters)
	if err != nil || checked != 52 || len(items) != 2 || items[0].Code != "R1-02" || items[1].Code != "R2-01" {
		t.Fatalf("checked=%d items=%v err=%v", checked, items, err)
	}
	partial := func(ctx context.Context, keyword, risk string, page int) (cmbCatalogPage, error) {
		if page == 2 {
			return cmbCatalogPage{51, nil}, nil
		}
		return fetch(ctx, keyword, risk, page)
	}
	if items, _, err := scanCmbWealthPool(context.Background(), partial); err == nil || items != nil {
		t.Fatalf("partial scan returned items=%v err=%v", items, err)
	}
	var pool cmbWealthPool
	at := time.Now()
	pool.record(items, at, nil)
	pool.record(nil, at.Add(time.Hour), errors.New("upstream unavailable"))
	if got := pool.snapshot; !got.Failed || !got.CheckedAt.Equal(at) || len(got.Items) != 2 {
		t.Fatalf("failed refresh replaced last complete snapshot: %+v", got)
	}
	pool.record([]cmbCatalogProduct{}, at.Add(2*time.Hour), nil)
	if got := pool.snapshot; got.Failed || !got.CheckedAt.After(at) || len(got.Items) != 0 {
		t.Fatalf("successful empty snapshot did not clear stale candidates: %+v", got)
	}
}

func TestCmbDisclosedMetricsAndCustomFilters(t *testing.T) {
	var item cmbCatalogProduct
	if err := json.Unmarshal([]byte(`{"code":"A1","risk":"R2","name":"稳健最短持有30天36号","ripcod":"A1","zprfDat":"2026年12月08日","zbasPrf":"2.40%–4.00%","pastPerf":{"tqilstw4z3":[{"zripCod":"A1","zprfTyp":"A","zyeaYld":"9.99"},{"zripCod":"X","zprfTyp":"D","zyeaYld":"8.88"},{"zripCod":"A1","zprfTyp":"D","zyeaYld":"2.75"}]}}`), &item); err != nil {
		t.Fatal(err)
	}
	item.readDisclosedMetrics()
	if item.HoldDays == nil || *item.HoldDays != 30 || item.YearReturnBP == nil || *item.YearReturnBP != 275 || item.PerformanceDate != "2026-12-08" {
		t.Fatalf("incorrect disclosed metrics: %+v", item)
	}
	filters, err := parseCmbPoolFilters(url.Values{
		"risk": {"R2"}, "basis_min_bp": {"240"}, "hold_max_days": {"30"}, "year_min_bp": {"275"}, "year_max_bp": {"300"},
	})
	if err != nil {
		t.Fatal(err)
	}
	unknown := item
	unknown.HoldDays = nil
	if got := filterCmbPool([]cmbCatalogProduct{unknown, item}, filters); len(got) != 1 {
		t.Fatalf("expected only the exact match, got %v", got)
	}
	if _, err := parseCmbPoolFilters(url.Values{"year_min_bp": {"400"}, "year_max_bp": {"200"}}); err == nil {
		t.Fatal("inverted return range accepted")
	}
}

func TestCmbManualScanCoalescesAndLimitsRequests(t *testing.T) {
	a := New(nil)
	a.cmbPool.wake = make(chan struct{}, 1)
	scan := func(want int) {
		t.Helper()
		w := httptest.NewRecorder()
		a.handleCmbWealthScan(w, nil)
		if w.Code != want {
			t.Fatalf("got status %d, want %d", w.Code, want)
		}
	}
	scan(http.StatusAccepted)
	scan(http.StatusConflict)
	<-a.cmbPool.wake
	a.cmbPool.record(nil, time.Now(), nil)
	scan(http.StatusTooManyRequests)
}
