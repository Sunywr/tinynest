package api

import (
	"context"
	"errors"
	"fmt"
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
	items, checked, err := scanCmbWealthPool(context.Background(), fetch)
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
