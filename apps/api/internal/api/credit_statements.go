package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"time"

	"tinynest/api/internal/db"
)

// card_statements holds what the BANK reported for one closing period. The
// ledger stays the accounting source. The repayment forecast and reconciliation
// can also show the bank report.
// ledger_charge_minor is derived from the journal for the same period so the
// two views can be compared without either one rewriting the other.
const cardStatementColumns = `
	SELECT s.id, s.account_id, a.name, s.period_start_on, s.period_end_on, s.due_on,
	       s.currency, s.amount_due_minor, s.review_reason,
	       COALESCE(src.source_count, 0) AS source_count,
	       COALESCE(src.email_source, 0) AS email_source,
	       pt.id AS placeholder_transaction_id,
	       pt.status AS placeholder_status
	FROM card_statements s
	JOIN accounts a ON a.household_id=s.household_id AND a.id=s.account_id
	LEFT JOIN (
		SELECT statement_id, COUNT(*) AS source_count,
		       MAX(CASE WHEN kind='email' THEN 1 ELSE 0 END) AS email_source
		FROM card_statement_sources
		WHERE household_id=?
		GROUP BY statement_id
	) src ON src.statement_id=s.id
	-- At most one placeholder row per statement is enforced by the primary key, so
	-- this join cannot multiply the list.
	LEFT JOIN statement_placeholders ph ON ph.household_id=s.household_id AND ph.statement_id=s.id
	LEFT JOIN transactions pt ON pt.household_id=ph.household_id AND pt.id=ph.transaction_id
	WHERE s.household_id=?
	ORDER BY s.period_end_on DESC, a.name ASC, s.id ASC`

func (a *API) handleListCardStatements(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	rows, err := a.DB.QueryContext(r.Context(), cardStatementColumns, p.HouseholdID, p.HouseholdID)
	if err != nil {
		internalErr(w, err)
		return
	}
	type statementRow struct {
		id, accountID, accountName, periodEnd, currency, reviewReason string
		emailSource                                                   bool
		amount, sourceCount                                           int64
		periodStart, dueOn, placeholderID, placeholderStatus          sql.NullString
	}
	list := []statementRow{}
	minStart, maxEnd := "", ""
	for rows.Next() {
		var row statementRow
		if err := rows.Scan(&row.id, &row.accountID, &row.accountName, &row.periodStart, &row.periodEnd, &row.dueOn,
			&row.currency, &row.amount, &row.reviewReason, &row.sourceCount, &row.emailSource,
			&row.placeholderID, &row.placeholderStatus); err != nil {
			_ = rows.Close()
			internalErr(w, err)
			return
		}
		if row.periodStart.Valid {
			if minStart == "" || row.periodStart.String < minStart {
				minStart = row.periodStart.String
			}
			if maxEnd == "" || row.periodEnd > maxEnd {
				maxEnd = row.periodEnd
			}
		}
		list = append(list, row)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		internalErr(w, err)
		return
	}
	if err := rows.Close(); err != nil {
		internalErr(w, err)
		return
	}

	type dailyCharge struct {
		on     string
		amount int64
	}
	chargesByAccount := map[string][]dailyCharge{}
	if minStart != "" {
		crows, err := a.DB.QueryContext(r.Context(), `
			SELECT t.account_id, e.occurred_on, COALESCE(SUM(l.credit_minor-l.debit_minor),0)
			FROM journal_entries e
			JOIN journal_lines l ON l.entry_id=e.id
			JOIN accounts a ON a.household_id=e.household_id AND a.ledger_code=l.account_code
			JOIN transactions t ON t.id=e.biz_id AND t.household_id=e.household_id
			WHERE e.household_id=? AND e.occurred_on>=? AND e.occurred_on<=?
			  AND e.status='posted' AND e.reversal_of IS NULL
			  AND t.status='posted'
			  AND a.ledger_code=l.account_code
			  AND (
			    (e.biz_type='expense' AND t.type='expense' AND t.account_id=a.id
			     AND NOT EXISTS (SELECT 1 FROM statement_placeholders ph
			       WHERE ph.household_id=t.household_id AND ph.transaction_id=t.id))
			    OR (e.biz_type='income' AND t.type='income' AND t.account_id=a.id)
			  )
			GROUP BY t.account_id, e.occurred_on`,
			p.HouseholdID, minStart, maxEnd)
		if err != nil {
			internalErr(w, err)
			return
		}
		for crows.Next() {
			var accountID, on string
			var total int64
			if err := crows.Scan(&accountID, &on, &total); err != nil {
				_ = crows.Close()
				internalErr(w, err)
				return
			}
			chargesByAccount[accountID] = append(chargesByAccount[accountID], dailyCharge{on: on, amount: total})
		}
		if err := crows.Err(); err != nil {
			_ = crows.Close()
			internalErr(w, err)
			return
		}
		if err := crows.Close(); err != nil {
			internalErr(w, err)
			return
		}
	}

	items := make([]map[string]any, 0, len(list))
	for _, s := range list {
		row := map[string]any{
			"id": s.id, "account_id": s.accountID, "account_name": s.accountName,
			"period_start_on": nullable(s.periodStart), "period_end_on": s.periodEnd,
			"due_on": nullable(s.dueOn), "currency": s.currency, "amount_due_minor": s.amount,
			"status": "pending_review", "review_reason": s.reviewReason, "source_count": s.sourceCount, "email_source": s.emailSource,
			"ledger_charge_minor": nil, "difference_minor": nil,
			"placeholder_transaction_id": nullable(s.placeholderID),
			"placeholder_state":          placeholderState(s.placeholderStatus),
		}
		if s.periodStart.Valid {
			var charge int64
			for _, dc := range chargesByAccount[s.accountID] {
				if dc.on >= s.periodStart.String && dc.on <= s.periodEnd {
					charge += dc.amount
				}
			}
			row["ledger_charge_minor"] = charge
			row["difference_minor"] = s.amount - charge
			if charge == s.amount && s.reviewReason == "" && placeholderState(s.placeholderStatus) != "awaiting_detail" {
				row["status"] = "reconciled"
			}
		}
		items = append(items, row)
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func nullable(value sql.NullString) any {
	if value.Valid {
		return value.String
	}
	return nil
}

// placeholderState tells the bill view whether a 待补明细 transaction still stands
// in for the missing details, so the operator can see a reversed placeholder that
// was never replaced instead of an unexplained gap.
func placeholderState(status sql.NullString) string {
	if !status.Valid {
		return ""
	}
	if status.String == "posted" {
		return "awaiting_detail"
	}
	return "reversed"
}

func nullableText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// statementSummaryReady is the only shape allowed into card_statements: a
// recognised closing date, a non-negative CNY amount and no review flag.
func statementSummaryReady(item statementMailPreview) bool {
	return item.NeedsReview == "" && item.StatementOn != "" &&
		item.AmountDue != nil && *item.AmountDue >= 0
}

// The digest pins one mailbox message to the card and period it describes, so a
// replayed mail is recognised without trusting the volatile IMAP UID.
func statementSourceDigest(target statementReadTarget, item statementMailPreview) string {
	sum := sha256.New()
	fmt.Fprintf(sum, "email\n%s\n%s\n%d\n%s\n%s\n%s\n%s\n%d\nCNY",
		target.provider, target.userID, item.UID, target.accountID,
		item.StatementOn, item.DueOn, target.tail, int64(*item.AmountDue))
	return hex.EncodeToString(sum.Sum(nil))
}

func (a *API) handleStatementSync(w http.ResponseWriter, r *http.Request) {
	provider := statementMailboxProvider(w, r)
	if provider == "" {
		return
	}
	version, ok := statementRequestVersion(w, r)
	if !ok {
		return
	}
	target, ok := a.prepareStatementRead(w, r, provider, version)
	if !ok {
		return
	}
	if !reserveStatementSlot(w) {
		return
	}
	defer func() { <-mailboxProbeSlots }()
	since := a.businessToday().AddDate(0, 0, -45)
	items, ok := a.readStatementMails(w, r, target,
		"statement_sync_failed", "无法读取账单邮件，请稍后重试", since)
	if !ok {
		return
	}

	result, err := a.saveStatementSync(r.Context(), target, items, false)
	if err != nil {
		writeStatementMailboxError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"since": since.Format(time.DateOnly), "created": result.created, "linked": result.linked,
		"conflicts": result.conflicts, "needs_review": len(items) - result.created - result.linked - result.conflicts,
		"items": result.reported,
	})
}

type statementSyncResult struct {
	created, linked, conflicts int
	reported                   []map[string]any
}

func (a *API) saveStatementSync(ctx context.Context, target statementReadTarget, items []statementMailPreview,
	automatic bool) (statementSyncResult, error) {
	result := statementSyncResult{reported: []map[string]any{}}
	var options *sql.TxOptions
	if automatic {
		options = &sql.TxOptions{Isolation: sql.LevelSerializable}
	}
	tx, err := a.DB.BeginTx(ctx, options)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	err = func() error {
		// Re-verify before writing: disabling the mailbox releases the binding
		// and rotating the authorisation code raises the config version.
		config, err := loadStatementMailbox(ctx, tx, principalOf(target), target.provider)
		if err != nil {
			return err
		}
		if config.version != target.version || config.cipher == "" {
			return errConflict
		}
		name, err := a.statementCardName(ctx, tx, target)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if name != target.cardName {
			return errConflict
		}
		var keyword string
		if err := tx.QueryRowContext(ctx, `SELECT subject_keyword FROM statement_mailbox_card_links
			WHERE household_id=? AND account_id=? AND user_id=? AND provider=?`,
			target.householdID, target.accountID, target.userID, target.provider).Scan(&keyword); err != nil {
			return err
		}
		if keyword != target.subjectKeyword {
			return errConflict
		}
		statementDay, err := a.statementCardDay(ctx, tx, target)
		if err != nil {
			return err
		}
		for _, item := range items {
			outcome, err := a.storeStatementSummary(ctx, tx, target, item, statementDay)
			if err != nil {
				return err
			}
			result.reported = append(result.reported, map[string]any{
				"statement_on": item.StatementOn, "due_on": item.DueOn, "result": outcome,
			})
			switch outcome {
			case "created":
				result.created++
			case "linked", "unchanged":
				result.linked++
			case "conflict":
				result.conflicts++
			}
		}
		p := principalOf(target)
		if automatic {
			p.Username = "statement-mailbox-worker"
			if err := a.maybePlaceSyncedStatement(ctx, tx, p, target.accountID, items); err != nil {
				return err
			}
		}
		if result.created+result.conflicts > 0 {
			return audit(ctx, tx, p, "sync_card_statement",
				"card_statement", target.accountID, fmt.Sprintf(
					`{"created":%d,"linked":%d,"conflicts":%d}`, result.created, result.linked, result.conflicts))
		}
		return nil
	}()
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func principalOf(target statementReadTarget) Principal {
	return Principal{HouseholdID: target.householdID, UserID: target.userID}
}

// storeStatementSummary records one recognised bank summary. An existing period
// keeps the amount first reported; a later disagreement only fills review_reason.
func (a *API) storeStatementSummary(ctx context.Context, tx *sql.Tx, target statementReadTarget,
	item statementMailPreview, statementDay int) (string, error) {
	if !statementSummaryReady(item) {
		return "needs_review", nil
	}
	amount := int64(*item.AmountDue)
	periodStart := item.PeriodStart
	if periodStart == "" {
		periodStart = statementPeriodStart(item.StatementOn, statementDay)
	}
	var statementID string
	var recordedAmount int64
	created := false
	err := tx.QueryRowContext(ctx, `SELECT id,amount_due_minor FROM card_statements
		WHERE household_id=? AND account_id=? AND period_end_on=?`,
		target.householdID, target.accountID, item.StatementOn).Scan(&statementID, &recordedAmount)
	if errors.Is(err, sql.ErrNoRows) {
		statementID = newID("stmt")
		if _, err := tx.ExecContext(ctx, `INSERT INTO card_statements
			(id,household_id,account_id,period_start_on,period_end_on,due_on,currency,
			 amount_due_minor,status,review_reason,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			statementID, target.householdID, target.accountID,
			nullableText(periodStart),
			item.StatementOn, nullableText(item.DueOn), "CNY", amount,
			"pending_review", "", a.nowUTC(), a.nowUTC()); err != nil {
			return "", err
		}
		created = true
		recordedAmount = amount
	} else if err != nil {
		return "", err
	}
	if err := a.recordStatementSource(ctx, tx, target, item, statementID); err != nil {
		return "", err
	}
	if created {
		return "created", nil
	}
	if recordedAmount != amount {
		_, err := tx.ExecContext(ctx, `UPDATE card_statements SET review_reason=?,updated_at=?
			WHERE household_id=? AND id=? AND review_reason=''`,
			"银行账单金额与已记录金额不一致，请核对", a.nowUTC(), target.householdID, statementID)
		if err != nil {
			return "", err
		}
		return "conflict", nil
	}
	return "linked", nil
}

// recordStatementSource stores the mailbox evidence once per digest, so replaying
// the same message changes nothing and adds no audit row.
func (a *API) recordStatementSource(ctx context.Context, tx *sql.Tx, target statementReadTarget,
	item statementMailPreview, statementID string) error {
	digest := statementSourceDigest(target, item)
	var seen int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM card_statement_sources
		WHERE household_id=? AND digest=?`, target.householdID, digest).Scan(&seen); err != nil {
		return err
	}
	if seen > 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO card_statement_sources
		(id,household_id,statement_id,kind,provider,user_id,uid,received_on,digest,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`,
		newID("srcs"), target.householdID, statementID, "email", target.provider, target.userID,
		item.UID, nullableText(item.ReceivedOn), digest, a.nowUTC())
	return err
}

func statementPeriodStart(periodEnd string, statementDay int) string {
	end, err := time.Parse(time.DateOnly, periodEnd)
	if err != nil || statementDay < 1 {
		return ""
	}
	return previousStatementClose(end, statementDay).AddDate(0, 0, 1).Format(time.DateOnly)
}

func (a *API) statementCardName(ctx context.Context, q db.Queryer, target statementReadTarget) (string, error) {
	var name string
	err := q.QueryRowContext(ctx, `
		SELECT a.name FROM accounts a
		JOIN statement_mailbox_card_links b ON b.household_id=a.household_id AND b.account_id=a.id
		JOIN users u ON u.household_id=b.household_id AND u.id=b.user_id
		WHERE a.household_id=? AND a.id=? AND a.kind='credit' AND a.status='active'
		  AND b.user_id=? AND b.provider=? AND u.status='active' AND u.role IN ('admin','member')`,
		target.householdID, target.accountID, target.userID, target.provider).Scan(&name)
	return name, err
}

func (a *API) statementCardDay(ctx context.Context, tx *sql.Tx, target statementReadTarget) (int, error) {
	var statementDay sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT statement_day FROM accounts
		WHERE household_id=? AND id=?`, target.householdID, target.accountID).Scan(&statementDay)
	if err != nil {
		return 0, err
	}
	return int(statementDay.Int64), nil
}
