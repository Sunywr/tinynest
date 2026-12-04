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

var errCashAdjustmentAccount = errors.New("仅可调整启用中的现金账户")

type cashBalanceAdjustmentInput struct {
	Expected *int64 `json:"expected_minor"`
	Balance  *int64 `json:"balance_minor"`
	Note     string `json:"note"`
}

func (a *API) handleCashBalanceAdjustment(w http.ResponseWriter, r *http.Request, input cashBalanceAdjustmentInput) {
	p, _ := principal(r)
	const maxMinor = 1<<53 - 1
	if input.Expected == nil || input.Balance == nil ||
		*input.Balance < -maxMinor || *input.Balance > maxMinor {
		writeErr(w, 400, "invalid_amount", "请输入有效余额")
		return
	}
	note := strings.TrimSpace(input.Note)
	if utf8.RuneCountInString(note) > 120 {
		writeErr(w, 400, "invalid_request", "备注最多 120 个字符")
		return
	}
	accountID := r.PathValue("id")
	ctx := r.Context()
	key := ""
	if supplied := idempotencyKey(r); supplied != "" {
		key = fmt.Sprintf("cash-adjust:%x", sha256.Sum256([]byte(p.HouseholdID+"\x00"+accountID+"\x00"+supplied)))
	}
	type result struct {
		Balance  money.Minor `json:"balance_minor"`
		Change   money.Minor `json:"change_minor"`
		EntryID  string      `json:"entry_id,omitempty"`
		Replayed bool        `json:"replayed,omitempty"`
	}
	var out result
	err := a.DB.WithTx(ctx, func(tx *sql.Tx) error {
		query := "SELECT kind,status,ledger_code FROM accounts WHERE household_id=? AND id=?"
		if a.DB.IsMySQL() {
			query += " FOR UPDATE"
		}
		var kind, status, code string
		if err := tx.QueryRowContext(ctx, query, p.HouseholdID, accountID).Scan(&kind, &status, &code); err != nil {
			return err
		}
		if kind != "cash" || status != "active" {
			return errCashAdjustmentAccount
		}
		current, err := db.Balance(ctx, tx, p.HouseholdID, code)
		if err != nil {
			return err
		}
		out.Balance = current
		if key != "" {
			err := tx.QueryRowContext(ctx, `SELECT id FROM journal_entries
				WHERE household_id=? AND biz_type=? AND biz_id=? AND idempotency_key=?`,
				p.HouseholdID, ledger.BizCashBalanceAdjustment, accountID, key).Scan(&out.EntryID)
			if err == nil {
				out.Replayed = true
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if current != money.Minor(*input.Expected) {
			return errConflict
		}
		target := money.Minor(*input.Balance)
		diff, err := money.Sub(target, current)
		if err != nil || diff == 0 {
			return err
		}
		entryID := newID("je")
		entry, err := ledger.AdjustCashBalance(ledger.Context{
			EntryID: entryID, BizID: accountID, OccurredOn: a.businessDate(),
		}, code, diff, note)
		if err != nil {
			return err
		}
		if err := db.SaveEntry(ctx, tx, entry, p.HouseholdID, key, p.Username); err != nil {
			return err
		}
		payload, err := json.Marshal(map[string]any{
			"entry_id": entryID, "before_minor": current, "after_minor": target, "change_minor": diff,
		})
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, p, "adjust_cash_balance", "account", accountID, string(payload)); err != nil {
			return err
		}
		out = result{Balance: target, Change: diff, EntryID: entryID}
		return nil
	})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeErr(w, 404, "not_found", "账户不存在")
	case errors.Is(err, errCashAdjustmentAccount):
		writeErr(w, 400, "invalid_account", err.Error())
	case errors.Is(err, errConflict):
		writeErr(w, 409, "balance_changed", "账户余额已变化，刷新余额后再调整")
	case err != nil:
		internalErr(w, err)
	case out.Change == 0:
		writeJSON(w, 200, out)
	default:
		writeJSON(w, 201, out)
	}
}
