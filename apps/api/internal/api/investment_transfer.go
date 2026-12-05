package api

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"tinynest/api/internal/db"
	"tinynest/api/internal/ledger"
	"tinynest/api/internal/money"
)

const investmentTransferKind = "investment_transfer"

type investmentTransferInput struct {
	ID           string `json:"id"`
	InvestmentID string `json:"investment_account_id"`
	CashID       string `json:"cash_account_id"`
	Direction    string `json:"direction"`
	On           string `json:"occurred_on"`
	Amount       int64  `json:"amount_minor"`
	Note         string `json:"note"`
}

func (a *API) handleInvestmentTransfer(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	var in investmentTransferInput
	if decode(r, &in) != nil || in.ID == "" || len(in.ID) > 80 ||
		(in.Direction != "deposit" && in.Direction != "withdraw") ||
		!validDate(in.On) || in.On > a.businessDate() || in.Amount <= 0 || in.Amount > 9_007_199_254_740_991 ||
		utf8.RuneCountInString(in.Note) > 100 {
		writeErr(w, 400, "invalid_request", "请检查转账金额、方向、日期及备注")
		return
	}

	in.Note = strings.TrimSpace(in.Note)
	payload, _ := json.Marshal(in)
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(payload))
	key := fmt.Sprintf("investment-transfer:%x", sha256.Sum256([]byte(p.HouseholdID+"\x00"+in.ID)))
	ctx := r.Context()
	var entryID string
	errConflict := errors.New("转账请求已用于另一笔记录")
	err := a.DB.WithTx(ctx, func(tx *sql.Tx) error {
		// Match the investment-operation lock order and keep replay reads current.
		if _, err := tx.ExecContext(ctx, "UPDATE investment_accounts SET updated_at=updated_at WHERE household_id=? AND id=?", p.HouseholdID, in.InvestmentID); err != nil {
			return err
		}
		var previous string
		query := "SELECT id,biz_id FROM journal_entries WHERE household_id=? AND idempotency_key=? AND biz_type=?"
		if a.DB.IsMySQL() {
			query += " FOR UPDATE"
		}
		err := tx.QueryRowContext(ctx, query, p.HouseholdID, key, investmentTransferKind).Scan(&entryID, &previous)
		if err == nil {
			if previous != fingerprint {
				return errConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var investmentName string
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(display_name,name) FROM investment_accounts WHERE household_id=? AND id=? AND status='active' AND kind IN ('security','wealth')",
			p.HouseholdID, in.InvestmentID).Scan(&investmentName); err != nil {
			return err
		}
		cash, err := loadActiveAccount(ctx, tx, p.HouseholdID, in.CashID)
		if err != nil {
			return err
		}
		if cash.Kind != "cash" {
			return sql.ErrNoRows
		}
		debit, credit := ledger.Subj("1020", in.InvestmentID), cash.Code
		if in.Direction == "withdraw" {
			debit, credit = credit, debit
		}
		note := in.Note
		if note == "" {
			note = investmentName
		}
		amount := money.Minor(in.Amount)
		entryID = newID("je")
		entry, err := ledger.New(entryID, investmentTransferKind, fingerprint, in.On,
			ledger.Line{Account: debit, Debit: amount, Memo: note},
			ledger.Line{Account: credit, Credit: amount, Memo: note})
		if err != nil {
			return err
		}
		if err := db.SaveEntry(ctx, tx, entry, p.HouseholdID, key, p.Username); err != nil {
			return err
		}
		return audit(ctx, tx, p, "investment_transfer", "journal_entry", entryID, "{}")
	})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeErr(w, 404, "not_found", "现金或投资账户不可用")
	case errors.Is(err, errConflict):
		writeErr(w, 409, "idempotency_conflict", errConflict.Error())
	case err != nil:
		internalErr(w, err)
	default:
		writeJSON(w, 200, map[string]string{"id": entryID})
	}
}
