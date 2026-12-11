package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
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
	if err := json.Unmarshal([]byte(`{"code":"A1","risk":"R2","name":"稳健最短持有30天36号","ripcod":"A1","zprfDat":"2026年12月08日","zbasPrf":"2.40%–4.00%","pastPerf":{"tqilstw4z3":[{"zripCod":"A1","zprfTyp":"A","zyeaYld":"1.52"},{"zripCod":"A1","zprfTyp":"B","zyeaYld":"2.47"},{"zripCod":"A1","zprfTyp":"C","zyeaYld":"2.63"},{"zripCod":"X","zprfTyp":"D","zyeaYld":"8.88"},{"zripCod":"A1","zprfTyp":"D","zyeaYld":"2.75"},{"zripCod":"A1","zprfTyp":"F","zyeaYld":"2.87","znavBdt":"20251110"}]}}`), &item); err != nil {
		t.Fatal(err)
	}
	item.readDisclosedMetrics()
	if item.HoldDays == nil || *item.HoldDays != 30 || item.YearReturnBP == nil || *item.YearReturnBP != 275 || item.PerformanceDate != "2026-12-08" {
		t.Fatalf("incorrect disclosed metrics: %+v", item)
	}
	if len(item.PeriodReturns) != 5 || item.PeriodReturns[0].Key != "1m" || item.PeriodReturns[0].AnnualBP != 152 ||
		item.PeriodReturns[2].Key != "6m" || item.PeriodReturns[2].AnnualBP != 263 ||
		item.PeriodReturns[4].Key != "since" || item.PeriodReturns[4].StartDate != "2025-11-10" {
		t.Fatalf("incorrect period returns: %+v", item.PeriodReturns)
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

func TestCmbWealthScoringAndRanking(t *testing.T) {
	intPtr := func(v int) *int { return &v }
	items := []cmbCatalogProduct{
		{
			Code: "TOP01", Name: "招银稳健7天", Risk: "R1", Basis: "2.40%–3.00%", Minimum: "1",
			HoldDays: intPtr(7), YearReturnBP: intPtr(275),
		},
		{
			Code: "REC01", Name: "招银稳健90天", Risk: "R2", Basis: "2.50%–3.20%", Minimum: "1",
			HoldDays: intPtr(90), YearReturnBP: intPtr(260),
		},
		{
			Code: "ALT01", Name: "新发稳健品", Risk: "R2", Basis: "2.60%–3.20%", Minimum: "1",
		},
		{
			Code: "NEG01", Name: "负收益短持", Risk: "R2", Basis: "3.00%–4.00%", Minimum: "1",
			HoldDays: intPtr(7), YearReturnBP: intPtr(-30),
		},
		{
			Code: "LOW01", Name: "长期限低收益", Risk: "R2", Basis: "1.80%–2.10%", Minimum: "10000",
			HoldDays: intPtr(365), YearReturnBP: intPtr(180),
		},
		{
			Code: "WIDE01", Name: "宽基准高波动", Risk: "R2", Basis: "2.00%–4.20%", Minimum: "100",
			HoldDays: intPtr(30), YearReturnBP: intPtr(700),
		},
	}

	filters, err := parseCmbPoolFilters(url.Values{"basis_min_bp": {""}, "basis_max_bp": {""}})
	if err != nil {
		t.Fatal(err)
	}
	ranked := filterCmbPool(items, filters)
	if len(ranked) != len(items) {
		t.Fatalf("got %d items, want %d", len(ranked), len(items))
	}
	byCode := map[string]cmbCatalogProduct{}
	for _, item := range ranked {
		byCode[item.Code] = item
	}

	if got := byCode["TOP01"]; got.Score != 90 || got.Recommendation != "强烈推荐" || got.ScoreBreakdown == nil || got.ScoreBreakdown.Risk != 20 || got.ScoreBreakdown.Liquidity != 20 {
		t.Fatalf("unexpected TOP01 score: %+v", got)
	}
	if got := byCode["REC01"]; got.Score != 75 || got.Recommendation != "推荐" {
		t.Fatalf("unexpected REC01 score: %+v", got)
	}
	if got := byCode["ALT01"]; got.Score != 62 || got.Recommendation != "备选" {
		t.Fatalf("unexpected ALT01 score: %+v", got)
	}
	if got := byCode["NEG01"]; got.Score != 60 || got.Recommendation != "谨慎" {
		t.Fatalf("negative return product must be downgraded to 谨慎: %+v", got)
	}
	if got := byCode["LOW01"]; got.Score != 46 || got.Recommendation != "谨慎" {
		t.Fatalf("unexpected LOW01 score: %+v", got)
	}
	// WIDE01: return(>600)=26, basis(mid=310=>20, span=220>150=>-2 => 18), risk(R2)=15, liquidity(30d)=14, threshold(100)=5 => 78
	if got := byCode["WIDE01"]; got.Score != 78 || got.Recommendation != "推荐" || got.ScoreBreakdown.Return != 26 || got.ScoreBreakdown.Basis != 18 {
		t.Fatalf("unexpected WIDE01 score: %+v", got)
	}

	// Verify descending score order: TOP01(90) > WIDE01(78) > REC01(75) > ALT01(62) > NEG01(60) > LOW01(46)
	wantOrder := []string{"TOP01", "WIDE01", "REC01", "ALT01", "NEG01", "LOW01"}
	for i, code := range wantOrder {
		if ranked[i].Code != code {
			t.Fatalf("rank %d: got %s (score=%d), want %s", i, ranked[i].Code, ranked[i].Score, code)
		}
	}
}

func TestNextCmbPoolSchedule(t *testing.T) {
	loc := shanghaiTZ()
	cases := []struct {
		now  time.Time
		want time.Time
	}{
		{time.Date(2026, 12, 11, 7, 59, 0, 0, loc), time.Date(2026, 12, 11, 8, 0, 0, 0, loc)},
		{time.Date(2026, 12, 11, 8, 0, 0, 0, loc), time.Date(2026, 12, 11, 20, 0, 0, 0, loc)},
		{time.Date(2026, 12, 11, 15, 30, 0, 0, loc), time.Date(2026, 12, 11, 20, 0, 0, 0, loc)},
		{time.Date(2026, 12, 11, 20, 0, 0, 0, loc), time.Date(2026, 12, 12, 8, 0, 0, 0, loc)},
		{time.Date(2026, 12, 11, 23, 59, 0, 0, loc), time.Date(2026, 12, 12, 8, 0, 0, 0, loc)},
	}
	for _, tc := range cases {
		got := nextCmbPoolSchedule(tc.now).In(loc)
		if !got.Equal(tc.want) {
			t.Fatalf("nextCmbPoolSchedule(%s) = %s, want %s", tc.now, got, tc.want)
		}
	}
}

func TestCmbWealthPoolPersistence(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), cmbPoolCacheFilename)
	days := 7
	yr := 284
	saved := []cmbCatalogProduct{{
		Code: "GY040221", Name: "工银7天", Risk: "R2", Basis: "1.60%-2.60%", Minimum: "1",
		HoldDays: &days, YearReturnBP: &yr,
		PeriodReturns: []cmbPeriodReturn{{Key: "1m", Label: "近一月", AnnualBP: 152}},
	}}
	checkedAt := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

	var writer cmbWealthPool
	writer.cachePath = cachePath
	writer.record(saved, checkedAt, nil)
	// A subsequent failed refresh must not overwrite the saved snapshot on disk.
	writer.record(nil, checkedAt.Add(time.Hour), errors.New("upstream timeout"))

	var reader cmbWealthPool
	reader.cachePath = cachePath
	if !reader.loadFromDisk() {
		t.Fatal("expected pool snapshot to restore from disk")
	}
	if reader.snapshot.CheckedAt == nil || !reader.snapshot.CheckedAt.Equal(checkedAt) ||
		len(reader.snapshot.Items) != 1 || reader.snapshot.Items[0].Code != "GY040221" ||
		len(reader.snapshot.Items[0].PeriodReturns) != 1 {
		t.Fatalf("unexpected restored snapshot: %+v", reader.snapshot)
	}
}
