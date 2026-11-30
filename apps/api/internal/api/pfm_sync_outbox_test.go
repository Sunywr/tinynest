package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
)

func TestPFMInboundRetryAndCorrectionUseOneBalancedLedger(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	ctx := context.Background()
	cash := c.mustOK("POST", "/api/v1/accounts", map[string]any{"kind": "cash", "name": "现金"})["id"].(string)
	category := c.firstCategory("income")
	var household string
	if err := database.QueryRow(`SELECT household_id FROM accounts WHERE id=?`, cash).Scan(&household); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO pfm_sync_households(household_id,enabled) VALUES(?,1)`, household); err != nil {
		t.Fatal(err)
	}
	api := New(database)
	apply := func(event pfmInboundEvent) (id string, err error) {
		err = database.WithTx(ctx, func(tx *sql.Tx) error {
			var applyErr error
			id, applyErr = api.applyPFMInbound(ctx, tx, household, event)
			return applyErr
		})
		return id, err
	}
	event := pfmInboundEvent{
		ID: "pfm-create-1", Operation: "create",
		Ledger: pfmLedgerEvent{Type: "income", Currency: "CNY", OccurredOn: "2026-11-22", AccountID: &cash, CategoryID: &category, AmountMinor: 1000},
	}
	original, err := apply(event)
	if err != nil {
		t.Fatal(err)
	}
	if replayed, err := apply(event); err != nil || replayed != original {
		t.Fatalf("retry returned (%s, %v), want (%s, nil)", replayed, err, original)
	}
	event.Ledger.AmountMinor = 2000
	if _, err := apply(event); !errors.Is(err, errPFMSyncConflict) {
		t.Fatalf("changed retry: %v", err)
	}
	event.ID, event.Operation, event.PreviousID = "pfm-correct-2", "correct", original
	replacement, err := apply(event)
	if err != nil {
		t.Fatal(err)
	}
	event.ID = "pfm-stale-correct-3"
	if _, err := apply(event); !errors.Is(err, errPFMSyncConflict) {
		t.Fatalf("stale correction: %v", err)
	}
	out := c.mustOK("GET", "/api/v1/accounts/"+cash, nil)
	if number(out["balance_minor"]) != 2000 {
		t.Fatalf("unexpected account balance: %v", out)
	}
	var count int
	if err := database.QueryRow(`SELECT COUNT(*) FROM pfm_sync_outbox`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("inbound event echoed: count=%d err=%v", count, err)
	}
	c.mustOK("DELETE", "/api/v1/transactions/"+replacement, nil)
	if err := database.QueryRow(`SELECT COUNT(*) FROM pfm_sync_outbox WHERE transaction_id=? AND operation='reverse'`, replacement).Scan(&count); err != nil || count != 1 {
		t.Fatalf("local reversal of PFM entry was not captured: count=%d err=%v", count, err)
	}
}

func TestPFMSyncOutboxCapturesOnlyNewUserTransactions(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()

	cash := c.mustOK("POST", "/api/v1/accounts", map[string]any{"kind": "cash", "name": "现金"})
	input := map[string]any{
		"type": "expense", "amount_minor": 1000, "occurred_on": "2026-11-22",
		"account_id": cash["id"], "category_id": c.firstCategory("expense"),
	}
	history := c.mustOK("POST", "/api/v1/transactions", input)["id"].(string)
	if _, err := database.Exec(`
		INSERT INTO pfm_sync_households (household_id, enabled)
		SELECT household_id, 1 FROM transactions WHERE id=?`, history); err != nil {
		t.Fatal(err)
	}

	c.mustOK("PATCH", "/api/v1/transactions/"+history, map[string]any{"amount_minor": 1500})
	root := c.mustOK("POST", "/api/v1/transactions", input)["id"].(string)
	if _, err := database.Exec(`UPDATE pfm_sync_outbox SET delivered_at=CURRENT_TIMESTAMP WHERE transaction_id=?`, root); err != nil {
		t.Fatal(err)
	}
	replacement := c.mustOK("PATCH", "/api/v1/transactions/"+root, map[string]any{"amount_minor": 2000})["id"].(string)
	if _, err := database.Exec(`UPDATE pfm_sync_outbox SET delivered_at=CURRENT_TIMESTAMP WHERE transaction_id=?`, replacement); err != nil {
		t.Fatal(err)
	}
	c.mustOK("DELETE", "/api/v1/transactions/"+replacement, nil)

	rows, err := database.Query(`SELECT operation, transaction_id, COALESCE(previous_id,''), payload_json
		FROM pfm_sync_outbox ORDER BY sequence_no`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	expected := []struct {
		operation, id, previousID string
		amount                    int64
	}{
		{"create", root, "", 1000},
		{"correct", replacement, root, 2000},
		{"reverse", replacement, replacement, 2000},
	}
	for _, want := range expected {
		if !rows.Next() {
			t.Fatalf("missing event %s: %v", want.operation, rows.Err())
		}
		var operation, id, previousID, payload string
		if err := rows.Scan(&operation, &id, &previousID, &payload); err != nil {
			t.Fatal(err)
		}
		var event pfmLedgerEvent
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			t.Fatal(err)
		}
		if operation != want.operation || id != want.id || previousID != want.previousID || event.AmountMinor != want.amount {
			t.Fatalf("unexpected event %s/%s/%s %s, want %+v", operation, id, previousID, payload, want)
		}
	}
	if rows.Next() || rows.Err() != nil {
		t.Fatalf("unexpected extra event or query error: %v", rows.Err())
	}
}
