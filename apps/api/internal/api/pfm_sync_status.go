package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

type pfmSyncStatus struct {
	State          string             `json:"state"`
	BillCandidates []pfmBillCandidate `json:"bill_candidates,omitempty"`
}

func (a *API) listPFMSyncStates(ctx context.Context, household string, ids []string) (map[string]string, error) {
	states := map[string]string{}
	if len(ids) == 0 {
		return states, nil
	}
	args := []any{household}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT transaction_id,delivered_at IS NOT NULL,error_code
		FROM pfm_sync_outbox WHERE household_id=? AND transaction_id IN (?`+
		strings.Repeat(",?", len(ids)-1)+`) ORDER BY sequence_no DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var done bool
		var code sql.NullString
		if err := rows.Scan(&id, &done, &code); err != nil {
			return nil, err
		}
		if _, exists := states[id]; !exists {
			states[id] = pfmState(done, code)
		}
	}
	return states, rows.Err()
}

func pfmState(done bool, code sql.NullString) string {
	if code.Valid && code.String == "cancelled" {
		return "cancelled"
	}
	if done {
		return "synced"
	}
	if code.Valid {
		return code.String
	}
	return "pending"
}

func (a *API) loadPFMSyncStatus(ctx context.Context, household, id string) (*pfmSyncStatus, error) {
	var done bool
	var code, candidates sql.NullString
	err := a.DB.QueryRowContext(ctx, `SELECT delivered_at IS NOT NULL,error_code,bill_candidates_json
		FROM pfm_sync_outbox WHERE household_id=? AND transaction_id=?
		ORDER BY sequence_no DESC LIMIT 1`, household, id).Scan(&done, &code, &candidates)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	status := &pfmSyncStatus{State: pfmState(done, code)}
	if candidates.Valid {
		if err := json.Unmarshal([]byte(candidates.String), &status.BillCandidates); err != nil {
			return nil, err
		}
	}
	return status, nil
}

func (a *API) choosePFMSyncBill(w http.ResponseWriter, r *http.Request, p Principal, id, billID string) {
	debtID, err := strconv.ParseInt(billID, 10, 64)
	if err != nil || debtID < 1 {
		writeErr(w, 400, "invalid_request", "PFM 账单编号无效")
		return
	}
	err = a.DB.WithTx(r.Context(), func(tx *sql.Tx) error {
		ctx := r.Context()
		query := `SELECT o.sequence_no,o.bill_candidates_json FROM pfm_sync_outbox o
			JOIN transactions t ON t.household_id=o.household_id AND t.id=o.transaction_id
			WHERE o.household_id=? AND o.transaction_id=? AND t.status='posted'
			  AND o.delivered_at IS NULL AND o.error_code='bill_required'`
		if a.DB.IsMySQL() {
			query += ` FOR UPDATE`
		}
		var sequence int64
		var raw sql.NullString
		if err := tx.QueryRowContext(ctx, query, p.HouseholdID, id).Scan(&sequence, &raw); err != nil {
			return err
		}
		var candidates []pfmBillCandidate
		if !raw.Valid || json.Unmarshal([]byte(raw.String), &candidates) != nil {
			return errPFMSyncBillRequired
		}
		for _, candidate := range candidates {
			if candidate.ID != billID {
				continue
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM pfm_sync_bill_choices WHERE household_id=? AND transaction_id=?`,
				p.HouseholdID, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO pfm_sync_bill_choices(household_id,transaction_id,pfm_debt_id)
				VALUES(?,?,?)`, p.HouseholdID, id, debtID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE pfm_sync_outbox SET error_code=NULL,retry_at=NULL,bill_candidates_json=NULL
				WHERE household_id=? AND sequence_no=?`, p.HouseholdID, sequence); err != nil {
				return err
			}
			return audit(ctx, tx, p, "pfm_sync_bill_selected", "transaction", id, billID)
		}
		return errPFMSyncBillRequired
	})
	switch {
	case errors.Is(err, errPFMSyncBillRequired), errors.Is(err, sql.ErrNoRows):
		writeErr(w, 409, "conflict", "账单选择已失效，请刷新流水后重试")
	case err != nil:
		internalErr(w, err)
	default:
		writeJSON(w, 200, map[string]string{"id": id, "state": "pending"})
	}
}
