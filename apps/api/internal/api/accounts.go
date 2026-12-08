package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"tinynest/api/internal/db"
	"tinynest/api/internal/ledger"
	"tinynest/api/internal/money"
)

func (a *API) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	includeSet := map[string]bool{}
	for _, raw := range strings.Split(r.URL.Query().Get("include"), ",") {
		token := strings.TrimSpace(raw)
		if token == "" {
			continue
		}
		if token != "credit_debt" && token != "investments" {
			writeErr(w, 400, "invalid_request", "include 仅支持 credit_debt/investments")
			return
		}
		includeSet[token] = true
	}
	rows, err := a.DB.QueryContext(r.Context(),
		`SELECT `+accountColumns+` FROM accounts WHERE household_id=? AND status<>'deleted' ORDER BY created_at,id`,
		p.HouseholdID)
	if err != nil {
		internalErr(w, err)
		return
	}
	type accountRow struct {
		id, kind, name, code, status string
		subtype, owner, note         sql.NullString
		statementDay, dueDay         sql.NullInt64
	}
	var list []accountRow
	for rows.Next() {
		var v accountRow
		if err := rows.Scan(&v.id, &v.kind, &v.name, &v.code, &v.status, &v.subtype, &v.owner, &v.note,
			&v.statementDay, &v.dueDay); err != nil {
			_ = rows.Close()
			internalErr(w, err)
			return
		}
		list = append(list, v)
	}
	// Close the rows BEFORE issuing per-account balance queries: the SQLite pool
	// is intentionally single-connection, so a nested query here would deadlock.
	if err := rows.Close(); err != nil {
		internalErr(w, err)
		return
	}
	codes := make([]string, 0, len(list))
	for _, v := range list {
		codes = append(codes, v.code)
	}
	balances, err := db.Balances(r.Context(), a.DB, p.HouseholdID, codes)
	if err != nil {
		internalErr(w, err)
		return
	}
	items := make([]map[string]any, 0, len(list))
	for _, v := range list {
		items = append(items, map[string]any{
			"id": v.id, "kind": v.kind, "subtype": nullString(v.subtype), "name": v.name,
			"owner_member_id": nullString(v.owner), "status": v.status, "note": nullString(v.note),
			"statement_day": nullInt64(v.statementDay), "due_day": nullInt64(v.dueDay),
			"balance_minor": balances[v.code],
		})
	}
	body := map[string]any{"items": items}
	if includeSet["credit_debt"] {
		plan, err := a.creditDebtPlan(r.Context(), p.HouseholdID, p.UserID, a.businessToday())
		if err != nil {
			internalErr(w, err)
			return
		}
		body["credit_debt"] = plan
	}
	if includeSet["investments"] {
		investmentQuery := strings.TrimSpace(r.URL.Query().Get("investment_q"))
		if utf8.RuneCountInString(investmentQuery) > 50 {
			writeErr(w, 400, "invalid_request", "投资搜索词过长")
			return
		}
		overview, err := a.investmentOverview(r.Context(), p.HouseholdID, investmentQuery)
		if err != nil {
			internalErr(w, err)
			return
		}
		if raw := r.URL.Query().Get("investment_page"); raw != "" {
			page, err := strconv.Atoi(raw)
			order := r.URL.Query().Get("investment_order")
			if err != nil || page < 1 || (order != "" && order != "asc" && order != "desc" && order != "dividend_desc") {
				writeErr(w, 400, "invalid_request", "投资分页或排序参数无效")
				return
			}
			size, ok := optionalPageSize(r, "investment_page_size", investmentPageSize)
			if !ok {
				writeErr(w, 400, "invalid_page", "每页条数无效")
				return
			}
			overview.paginate(page, order, size)
		}
		if raw := r.URL.Query().Get("investment_history_page"); raw != "" {
			page, err := strconv.Atoi(raw)
			if err != nil || page < 1 {
				writeErr(w, 400, "invalid_request", "投资流水页码无效")
				return
			}
			size, ok := optionalPageSize(r, "investment_history_page_size", 20)
			if !ok {
				writeErr(w, 400, "invalid_page", "每页条数无效")
				return
			}
			if err = a.investmentHistory(r.Context(), p.HouseholdID, page, overview, size); err != nil {
				internalErr(w, err)
				return
			}
			overview.Monthly, err = a.investmentMonthly(r.Context(), p.HouseholdID)
			if err != nil {
				internalErr(w, err)
				return
			}
		}

		if r.URL.Query().Get("investment_closed") == "1" {
			closed, err := a.closedAllocationHoldings(r.Context(), p.HouseholdID)
			if err != nil {
				internalErr(w, err)
				return
			}
			body["closed_holdings"] = closed
		}
		body["investments"] = overview
	}
	writeJSON(w, 200, body)
}

func optionalPageSize(r *http.Request, key string, fallback int) (int, bool) {
	if !r.URL.Query().Has(key) {
		return fallback, true
	}
	size, err := strconv.Atoi(r.URL.Query().Get(key))
	return size, err == nil && size >= 1 && size <= 50
}

func nullString(v sql.NullString) any {
	if !v.Valid {
		return nil
	}
	return v.String
}

func nullInt64(v sql.NullInt64) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}

func validAccountName(name string) bool {
	length := utf8.RuneCountInString(name)
	return length >= 1 && length <= 100
}

// accountCycle validates an optional credit-card statement/due day pair.
// The two values are kept together: a card is either fully configured or not.
func accountCycle(kind string, statementDay, dueDay *int64) (stmt, due any, problem string) {
	if kind != "credit" {
		if statementDay != nil || dueDay != nil {
			return nil, nil, "现金账户不需要账单日/还款日"
		}
		return nil, nil, ""
	}
	if statementDay == nil && dueDay == nil {
		return nil, nil, ""
	}
	if statementDay == nil || dueDay == nil {
		return nil, nil, "账单日与还款日须同时设置"
	}
	if *statementDay < 1 || *statementDay > 31 || *dueDay < 1 || *dueDay > 31 {
		return nil, nil, "账单日与还款日须为 1 至 31"
	}
	return *statementDay, *dueDay, ""
}

func (a *API) handleCreateAccount(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	var in struct {
		Kind         string  `json:"kind"`
		Name         string  `json:"name"`
		Subtype      *string `json:"subtype"`
		OwnerMember  *string `json:"owner_member_id"`
		Note         *string `json:"note"`
		OpeningMinor int64   `json:"opening_minor"`
		StatementDay *int64  `json:"statement_day"`
		DueDay       *int64  `json:"due_day"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, 400, "invalid_request", "请求格式不正确")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Kind != "cash" && in.Kind != "credit" {
		writeErr(w, 400, "invalid_request", "kind 必须为 cash/credit")
		return
	}
	if !validAccountName(in.Name) {
		writeErr(w, 400, "invalid_request", "账户名称须为 1 至 100 个字符")
		return
	}
	statementDay, dueDay, cycleProblem := accountCycle(in.Kind, in.StatementDay, in.DueDay)
	if cycleProblem != "" {
		writeErr(w, 400, "invalid_request", cycleProblem)
		return
	}
	opening := money.Minor(in.OpeningMinor)
	if opening < 0 {
		writeErr(w, 400, "invalid_amount", "期初金额不能为负")
		return
	}
	id := newID("acc")
	code := accountLedgerCode(in.Kind, id)
	err := a.DB.WithTx(r.Context(), func(tx *sql.Tx) error {
		if err := a.validateAccountOwner(r, tx, p.HouseholdID, in.OwnerMember); err != nil {
			return err
		}
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO accounts
			(id,household_id,kind,subtype,name,owner_member_id,ledger_code,note,statement_day,due_day)
			VALUES(?,?,?,?,?,?,?,?,?,?)`,
			id, p.HouseholdID, in.Kind, in.Subtype, in.Name, in.OwnerMember, code, in.Note, statementDay, dueDay); err != nil {
			return err
		}
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO ledger_accounts
			(id,household_id,code,name,category,ref_type,ref_id) VALUES(?,?,?,?,?,'account',?)`,
			newID("la"), p.HouseholdID, code, in.Name, accountLedgerCategory(in.Kind), id); err != nil {
			return err
		}
		if opening > 0 {
			entryID := newID("je")
			entryContext := ledger.Context{EntryID: entryID, BizID: id, OccurredOn: a.businessDate()}
			var entry *ledger.Entry
			var entryErr error
			if in.Kind == "credit" {
				// A credit account opens with a liability: 借 期初权益 / 贷 信用卡欠款.
				entry, entryErr = ledger.OpeningBalance(entryContext, code, opening)
			} else {
				entry, entryErr = ledger.OpeningCash(entryContext, id, opening)
			}
			if entryErr != nil {
				return entryErr
			}
			if err := db.SaveEntry(r.Context(), tx, entry, p.HouseholdID, "", p.Username); err != nil {
				return err
			}
			if _, err := tx.ExecContext(r.Context(),
				`INSERT INTO account_opening_balances(id,account_id,amount_minor,entry_id) VALUES(?,?,?,?)`,
				newID("ob"), id, int64(opening), entryID); err != nil {
				return err
			}
		}
		return audit(r.Context(), tx, p, "create_account", "account", id, "{}")
	})
	if errors.Is(err, errInvalidAccountOwner) {
		writeErr(w, 400, "invalid_request", err.Error())
		return
	}
	if err != nil {
		internalErr(w, err)
		return
	}
	balance, err := db.Balance(r.Context(), a.DB, p.HouseholdID, code)
	if err != nil {
		internalErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": id, "name": in.Name, "kind": in.Kind, "ledger_code": code,
		"opening_minor": opening, "balance_minor": balance,
		"statement_day": statementDay, "due_day": dueDay,
	})
}

func (a *API) handleGetAccount(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	info, err := loadAccount(r.Context(), a.DB, p.HouseholdID, r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, 404, "not_found", "账户不存在")
		return
	}
	if err != nil {
		internalErr(w, err)
		return
	}
	balance, err := db.Balance(r.Context(), a.DB, p.HouseholdID, info.Code)
	if err != nil {
		internalErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"id": info.ID, "kind": info.Kind, "subtype": nullString(info.Subtype), "name": info.Name,
		"owner_member_id": nullString(info.Owner), "status": info.Status, "note": nullString(info.Note),
		"statement_day": nullInt64(info.StatementDay), "due_day": nullInt64(info.DueDay),
		"ledger_code": info.Code, "balance_minor": balance,
	})
}

// accountUpdateRejected carries a client-facing validation message for PATCH.
type accountUpdateRejected struct{ msg string }

func (e *accountUpdateRejected) Error() string { return e.msg }

// parseCyclePatch distinguishes an absent field (keep existing) from explicit
// null (clear) and validates the 1..31 range.
func parseCyclePatch(raw json.RawMessage, existing sql.NullInt64) (sql.NullInt64, error) {
	if len(raw) == 0 {
		return existing, nil
	}
	if strings.TrimSpace(string(raw)) == "null" {
		return sql.NullInt64{}, nil
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil || n < 1 || n > 31 {
		return sql.NullInt64{}, &accountUpdateRejected{"账单日与还款日须为 1 至 31"}
	}
	return sql.NullInt64{Int64: n, Valid: true}, nil
}

func (a *API) handleUpdateAccount(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	var in struct {
		BalanceAdjustment *cashBalanceAdjustmentInput `json:"balance_adjustment"`
		Name              *string                     `json:"name"`
		Subtype           *string                     `json:"subtype"`
		OwnerMember       *string                     `json:"owner_member_id"`
		Note              *string                     `json:"note"`
		Status            *string                     `json:"status"`
		StatementDay      json.RawMessage             `json:"statement_day"`
		DueDay            json.RawMessage             `json:"due_day"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, 400, "invalid_request", "请求格式不正确")
		return
	}
	hasCycle := len(in.StatementDay) > 0 || len(in.DueDay) > 0
	hasMetadata := in.Name != nil || in.Subtype != nil || in.OwnerMember != nil || in.Note != nil || in.Status != nil || hasCycle
	if in.BalanceAdjustment != nil {
		if hasMetadata {
			writeErr(w, 400, "invalid_request", "余额调整须单独保存")
			return
		}
		a.handleCashBalanceAdjustment(w, r, *in.BalanceAdjustment)
		return
	}
	if !hasMetadata {
		writeErr(w, 400, "invalid_request", "请提供要修改的账户资料")
		return
	}
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
		if !validAccountName(*in.Name) {
			writeErr(w, 400, "invalid_request", "账户名称须为 1 至 100 个字符")
			return
		}
	}
	if in.Status != nil && *in.Status != "active" && *in.Status != "disabled" {
		writeErr(w, 400, "invalid_request", "账户状态无效")
		return
	}
	id := r.PathValue("id")
	err := a.DB.WithTx(r.Context(), func(tx *sql.Tx) error {
		if err := a.validateAccountOwner(r, tx, p.HouseholdID, in.OwnerMember); err != nil {
			return err
		}
		var code, kind string
		var existingStatement, existingDue sql.NullInt64
		query := `SELECT ledger_code,kind,statement_day,due_day FROM accounts WHERE id=? AND household_id=? AND status<>'deleted'`
		if a.DB.IsMySQL() {
			query += " FOR UPDATE"
		}
		if err := tx.QueryRowContext(r.Context(), query, id, p.HouseholdID).
			Scan(&code, &kind, &existingStatement, &existingDue); err != nil {
			return err
		}
		if hasCycle {
			if kind != "credit" {
				return &accountUpdateRejected{"现金账户不需要账单日/还款日"}
			}
			nextStatement, err := parseCyclePatch(in.StatementDay, existingStatement)
			if err != nil {
				return err
			}
			nextDue, err := parseCyclePatch(in.DueDay, existingDue)
			if err != nil {
				return err
			}
			if nextStatement.Valid != nextDue.Valid {
				return &accountUpdateRejected{"账单日与还款日须同时设置或同时清除"}
			}
			if _, err := tx.ExecContext(r.Context(),
				`UPDATE accounts SET statement_day=?,due_day=? WHERE id=? AND household_id=? AND status<>'deleted'`,
				nullInt64(nextStatement), nullInt64(nextDue), id, p.HouseholdID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(r.Context(), `UPDATE accounts SET
			name=COALESCE(?,name), status=COALESCE(?,status),
			subtype=CASE WHEN ? IS NULL THEN subtype ELSE NULLIF(?,'') END,
			owner_member_id=CASE WHEN ? IS NULL THEN owner_member_id ELSE NULLIF(?,'') END,
			note=CASE WHEN ? IS NULL THEN note ELSE NULLIF(?,'') END
			WHERE id=? AND household_id=? AND status<>'deleted'`,
			in.Name, in.Status, in.Subtype, in.Subtype, in.OwnerMember, in.OwnerMember, in.Note, in.Note,
			id, p.HouseholdID); err != nil {
			return err
		}
		if in.Name != nil {
			if _, err := tx.ExecContext(r.Context(), `UPDATE ledger_accounts SET name=? WHERE code=? AND household_id=?`,
				*in.Name, code, p.HouseholdID); err != nil {
				return err
			}
		}
		return audit(r.Context(), tx, p, "update_account", "account", id, "{}")
	})
	var rejected *accountUpdateRejected
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeErr(w, 404, "not_found", "账户不存在")
	case errors.Is(err, errInvalidAccountOwner):
		writeErr(w, 400, "invalid_request", err.Error())
	case errors.As(err, &rejected):
		writeErr(w, 400, "invalid_request", rejected.msg)
	case err != nil:
		internalErr(w, err)
	default:
		writeJSON(w, 200, map[string]string{"id": id})
	}
}

// handleDeleteAccount is a SOFT delete: status='deleted' keeps the balance and
// every historical journal line; the account can no longer be used for new
// transactions.
func (a *API) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	id := r.PathValue("id")
	err := a.DB.WithTx(r.Context(), func(tx *sql.Tx) error {
		result, err := tx.ExecContext(r.Context(),
			`UPDATE accounts SET status='deleted' WHERE id=? AND household_id=? AND status<>'deleted'`,
			id, p.HouseholdID)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			var existing string
			return tx.QueryRowContext(r.Context(),
				`SELECT id FROM accounts WHERE id=? AND household_id=? AND status='deleted'`, id, p.HouseholdID).Scan(&existing)
		}
		if _, err := tx.ExecContext(r.Context(), `DELETE FROM statement_mailbox_card_links WHERE household_id=? AND account_id=?`,
			p.HouseholdID, id); err != nil {
			return err
		}
		return audit(r.Context(), tx, p, "delete_account", "account", id, "{}")
	})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeErr(w, 404, "not_found", "账户不存在")
	case err != nil:
		internalErr(w, err)
	default:
		writeJSON(w, 200, map[string]any{"id": id, "status": "deleted"})
	}
}

// handleAccountJournal returns a page of journal entries that touched this
// account's ledger code. change_minor is signed: positive = debit.
func (a *API) handleAccountJournal(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	info, err := loadAccount(r.Context(), a.DB, p.HouseholdID, r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, 404, "not_found", "账户不存在")
		return
	}
	if err != nil {
		internalErr(w, err)
		return
	}
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			writeErr(w, 400, "invalid_request", "流水每页须为 1 至 100 条")
			return
		}
	}
	var total int
	if err := a.DB.QueryRowContext(r.Context(), `SELECT COUNT(DISTINCT l.entry_id)
		FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id
		WHERE e.household_id=? AND l.account_code=?`, p.HouseholdID, info.Code).Scan(&total); err != nil {
		internalErr(w, err)
		return
	}
	filter := ""
	args := []any{p.HouseholdID, info.Code}
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		var on, created string
		err := a.DB.QueryRowContext(r.Context(), `SELECT e.occurred_on,e.created_at FROM journal_entries e
			WHERE e.household_id=? AND e.id=? AND EXISTS (
				SELECT 1 FROM journal_lines l WHERE l.entry_id=e.id AND l.account_code=?)`,
			p.HouseholdID, cursor, info.Code).Scan(&on, &created)
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, 400, "invalid_request", "流水分页游标无效")
			return
		}
		if err != nil {
			internalErr(w, err)
			return
		}
		filter = " AND (e.occurred_on,e.created_at,e.id) < (?,?,?)"
		args = append(args, on, created, cursor)
	}
	offset := 0
	if raw := r.URL.Query().Get("page"); raw != "" {
		page, err := strconv.Atoi(raw)
		if err != nil || page < 1 || r.URL.Query().Get("cursor") != "" {
			writeErr(w, 400, "invalid_page", "流水页码无效")
			return
		}
		page = min(page, max(1, (total+limit-1)/limit))
		offset = (page - 1) * limit
	}
	args = append(args, limit+1, offset)
	rows, err := a.DB.QueryContext(r.Context(), `
		SELECT page.id,page.occurred_on,page.biz_type,page.reversal_of,page.delta,COALESCE(page.adjustment_note,t.note)
		FROM (
			SELECT e.id,e.household_id,e.biz_id,e.occurred_on,e.created_at,e.biz_type,e.reversal_of,
			       SUM(l.debit_minor-l.credit_minor) AS delta,
			       MAX(CASE WHEN e.biz_type IN ('cash_balance_adjustment','credit_history_adjustment','investment_transfer') THEN l.memo END) AS adjustment_note
			FROM journal_entries e JOIN journal_lines l ON l.entry_id=e.id
			WHERE e.household_id=? AND l.account_code=?`+filter+`
			GROUP BY e.id,e.household_id,e.biz_id,e.occurred_on,e.biz_type,e.reversal_of,e.created_at
			ORDER BY e.occurred_on DESC,e.created_at DESC,e.id DESC LIMIT ? OFFSET ?
		) page
		LEFT JOIN transactions t ON t.household_id=page.household_id AND t.id=page.biz_id AND t.entry_id=page.id
		ORDER BY page.occurred_on DESC,page.created_at DESC,page.id DESC`, args...)
	if err != nil {
		internalErr(w, err)
		return
	}
	defer rows.Close()
	type item struct {
		ID         string  `json:"id"`
		Date       string  `json:"occurred_on"`
		Kind       string  `json:"kind"`
		ReversalOf *string `json:"reversal_of"`
		Change     int64   `json:"change_minor"`
		Note       string  `json:"note,omitempty"`
	}
	items := []item{}
	for rows.Next() {
		var line item
		var reversal, note sql.NullString
		if err := rows.Scan(&line.ID, &line.Date, &line.Kind, &reversal, &line.Change, &note); err != nil {
			internalErr(w, err)
			return
		}
		if reversal.Valid {
			line.ReversalOf = &reversal.String
		}
		line.Note = note.String
		items = append(items, line)
	}
	if err := rows.Err(); err != nil {
		internalErr(w, err)
		return
	}
	var next *string
	if len(items) > limit {
		items = items[:limit]
		next = &items[limit-1].ID
	}
	writeJSON(w, 200, map[string]any{"items": items, "limit": limit, "next_cursor": next, "total_pages": (total + limit - 1) / limit})
}

// handleAccountTransfer moves money between accounts:
//   - cash -> cash: ledger.Transfer (net worth unchanged)
//   - cash -> credit: ledger.RepayCredit (a repayment, never a new expense)
//
// credit -> cash is rejected: money does not flow out of a liability account.
func (a *API) handleAccountTransfer(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	var in struct {
		FromAccountID string  `json:"from_account_id"`
		DiscountMinor int64   `json:"discount_minor"`
		BillPeriodEnd string  `json:"bill_period_end_on"`
		ToAccountID   string  `json:"to_account_id"`
		AmountMinor   int64   `json:"amount_minor"`
		OccurredOn    string  `json:"occurred_on"`
		Note          *string `json:"note"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, 400, "invalid_request", "请求格式不正确")
		return
	}
	amount := money.Minor(in.AmountMinor)
	if err := money.MustPositive(amount); err != nil || !validDate(in.OccurredOn) {
		writeErr(w, 400, "invalid_amount", "金额必须为正整数分，日期须为 YYYY-MM-DD")
		return
	}
	if in.DiscountMinor < 0 || in.DiscountMinor > in.AmountMinor {
		writeErr(w, 400, "invalid_amount", "优惠金额须在零与还款金额之间")
		return
	}
	if (in.DiscountMinor > 0 || in.BillPeriodEnd != "") && in.OccurredOn > a.businessDate() {
		writeErr(w, 400, "invalid_request", "还款日期不能晚于今天")
		return
	}
	key := idempotencyKey(r)
	txID, entryID := newID("tx"), newID("je")
	var replayID string
	err := a.DB.WithTx(r.Context(), func(tx *sql.Tx) error {
		if in.BillPeriodEnd != "" {
			if err := a.lockRepaymentCard(r.Context(), tx, p.HouseholdID, in.ToAccountID); err != nil {
				return err
			}
		}
		if key != "" {
			existing, err := findReplayedTransaction(r, tx, p.HouseholdID, key)
			if err != nil {
				return err
			}
			if existing != "" {
				replayID = existing
				return nil
			}
		}
		note := ""
		if in.Note != nil {
			note = strings.TrimSpace(*in.Note)
		}
		if note == "" {
			note = "账户转账"
		}
		return a.saveTransfer(r, tx, p, transferInput{
			FromAccountID: in.FromAccountID,
			ToAccountID:   in.ToAccountID,
			Amount:        amount,
			Discount:      money.Minor(in.DiscountMinor),
			BillPeriodEnd: in.BillPeriodEnd,
			OccurredOn:    in.OccurredOn,
			Note:          &note,
			Key:           key,
		}, txID, entryID)
	})
	if err != nil && key != "" && replayID == "" {
		if committed, lookupErr := a.lookupReplay(r, p.HouseholdID, key); lookupErr == nil && committed != "" {
			replayID, err = committed, nil
		}
	}
	if replayID != "" {
		writeJSON(w, http.StatusOK, map[string]any{"id": replayID, "status": "posted", "replayed": true})
		return
	}
	if err != nil {
		writeErr(w, 400, "invalid_request", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": txID, "entry_id": entryID, "status": "posted"})
}
