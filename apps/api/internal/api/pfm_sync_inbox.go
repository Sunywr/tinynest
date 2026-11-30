package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"

	"tinynest/api/internal/db"
	"tinynest/api/internal/money"
)

var errPFMSyncConflict = errors.New("同步冲突：流水已修改或同步事件内容不一致")

// pfmInboundEvent contains references already resolved to TinyNest IDs.
type pfmInboundEvent struct {
	ID         string
	Operation  string
	PreviousID string
	Ledger     pfmLedgerEvent
}

// applyPFMInbound books a PFM event in the caller's transaction. Its receipt
// commits with the journal and is returned on identical delivery retries.
func (a *API) applyPFMInbound(ctx context.Context, tx *sql.Tx, householdID string, event pfmInboundEvent) (string, error) {
	if event.ID == "" || len(event.ID) > 191 {
		return "", errors.New("同步事件编号无效")
	}
	switch event.Operation {
	case "create":
		if event.PreviousID != "" {
			return "", errPFMSyncConflict
		}
	case "correct", "reverse":
		if event.PreviousID == "" {
			return "", errPFMSyncConflict
		}
	default:
		return "", errors.New("同步动作无效")
	}

	configQuery := `SELECT enabled FROM pfm_sync_households WHERE household_id=?`
	if a.DB.IsMySQL() {
		configQuery += ` FOR UPDATE`
	}
	var enabled bool
	if err := tx.QueryRowContext(ctx, configQuery, householdID).Scan(&enabled); err != nil {
		return "", err
	}
	if !enabled {
		return "", errors.New("家庭未启用 PFM 同步")
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(payload)
	digest := hex.EncodeToString(hash[:])
	var id, previousDigest string
	err = tx.QueryRowContext(ctx, `SELECT transaction_id,payload_digest FROM pfm_sync_inbox
		WHERE household_id=? AND event_id=?`, householdID, event.ID).Scan(&id, &previousDigest)
	if err == nil {
		if digest != previousDigest {
			return "", errPFMSyncConflict
		}
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}

	p := Principal{HouseholdID: householdID, Username: "pfm-sync"}
	if event.PreviousID != "" {
		old, err := a.loadTransactionRow(ctx, tx, householdID, event.PreviousID, true)
		if err != nil {
			return "", err
		}
		if old.Status != "posted" {
			return "", errPFMSyncConflict
		}
		if err := a.reversePosted(ctx, tx, p, old, newID("je")); err != nil {
			return "", err
		}
	}
	id = event.PreviousID
	if event.Operation != "reverse" {
		posting := event.Ledger
		amount := money.Minor(posting.AmountMinor)
		if posting.Currency != "CNY" || money.MustPositive(amount) != nil || !validDate(posting.OccurredOn) {
			return "", errors.New("同步金额、币种或业务日期无效")
		}
		values := transactionValues{
			Type: posting.Type, Amount: amount, OccurredOn: posting.OccurredOn,
			CategoryID: posting.CategoryID, AccountID: posting.AccountID, ToAccountID: posting.ToAccountID,
			MemberID: posting.MemberID, Note: posting.Note,
		}
		request := (&http.Request{}).WithContext(ctx)
		if err := a.validateMemberInput(request, tx, householdID, values.MemberID); err != nil {
			return "", err
		}
		id = newID("tx")
		entryID := newID("je")
		entry, err := a.buildTransactionEntry(ctx, tx, householdID, values, id, entryID)
		if err != nil {
			return "", err
		}
		if err := db.SaveEntry(ctx, tx, entry, householdID, "", p.Username); err != nil {
			return "", err
		}
		if err := insertTransactionRow(ctx, tx, householdID, values, id, entryID, "", p.Username); err != nil {
			return "", err
		}
	}
	if err := audit(ctx, tx, p, "pfm_sync_"+event.Operation, "transaction", id, event.ID); err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO pfm_sync_inbox
		(household_id,event_id,transaction_id,payload_digest) VALUES(?,?,?,?)`, householdID, event.ID, id, digest)
	return id, err
}
