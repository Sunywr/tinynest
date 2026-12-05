package api

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"tinynest/api/internal/db"
)

// StartStatementWorker uses the same read-only mailbox connection and statement
// writer as a user-initiated sync. Only this worker may auto-post a placeholder.
func (a *API) StartStatementWorker(ctx context.Context) {
	go func() {
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		for ctx.Err() == nil {
			a.syncAutomaticStatements(ctx)
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
}

func (a *API) syncAutomaticStatements(ctx context.Context) {
	targets, err := a.automaticStatementTargets(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("automatic statement sync could not list bindings")
		}
		return
	}
	var checked, failed int
	for _, target := range targets {
		if ctx.Err() != nil {
			return
		}
		read, err := a.syncAutomaticStatement(ctx, target)
		if read && err == nil {
			checked++
		}
		if err != nil && ctx.Err() == nil && !errors.Is(err, errUnsupportedStatementCard) &&
			!errors.Is(err, errConflict) && !errors.Is(err, sql.ErrNoRows) {
			// IMAP errors can include mailbox addresses or message text.
			slog.Warn("automatic statement sync failed", "account_id", target.accountID, "provider", target.provider)
			failed++
		}
	}
	if ctx.Err() == nil {
		slog.Info("automatic statement sync completed", "bindings", len(targets), "checked", checked, "failed", failed)
	}
}

func (a *API) automaticStatementTargets(ctx context.Context) ([]statementReadTarget, error) {
	rows, err := a.DB.QueryContext(ctx, `
		SELECT b.household_id,b.account_id,b.user_id,b.provider,c.version
		FROM statement_mailbox_card_links b
		JOIN statement_mailbox_configs c ON c.household_id=b.household_id AND c.user_id=b.user_id AND c.provider=b.provider
		JOIN accounts a ON a.household_id=b.household_id AND a.id=b.account_id
		JOIN users u ON u.household_id=b.household_id AND u.id=b.user_id
		WHERE a.kind='credit' AND a.status='active' AND u.status='active'
		  AND u.role IN ('admin','member') AND c.auth_code_cipher<>''
		ORDER BY b.household_id,b.account_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var targets []statementReadTarget
	for rows.Next() {
		var t statementReadTarget
		if err := rows.Scan(&t.householdID, &t.accountID, &t.userID, &t.provider, &t.version); err != nil {
			return nil, err
		}
		targets = append(targets, t)
	}
	return targets, rows.Err()
}

func (a *API) syncAutomaticStatement(ctx context.Context, target statementReadTarget) (bool, error) {
	select {
	case mailboxProbeSlots <- struct{}{}:
		defer func() { <-mailboxProbeSlots }()
	case <-ctx.Done():
		return false, ctx.Err()
	default:
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := a.resolveStatementRead(ctx, &target); err != nil {
		return false, err
	}
	period := statementDateRange{start: a.businessToday().AddDate(0, 0, -45)}
	items, err := a.fetchStatementWindow(ctx, target, period)
	if err != nil {
		return false, err
	}
	if len(items) == 0 {
		return true, nil
	}
	_, err = a.saveStatementSync(ctx, target, items, true)
	return true, err
}

func (a *API) maybePlaceSyncedStatement(ctx context.Context, tx *sql.Tx, p Principal,
	accountID string, items []statementMailPreview) error {
	var source statementPlaceholderSource
	var start, due sql.NullString
	var status, reason string
	err := tx.QueryRowContext(ctx, `
		SELECT id,period_start_on,period_end_on,due_on,amount_due_minor,status,review_reason
		FROM card_statements
		WHERE household_id=? AND account_id=? AND currency='CNY'
		ORDER BY period_end_on DESC LIMIT 1`, p.HouseholdID, accountID).
		Scan(&source.statementID, &start, &source.periodEnd, &due, &source.amountMinor, &status, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	source.periodStart, source.reportedDue = start.String, due.String
	today := a.businessToday()
	todayOn := today.Format(time.DateOnly)
	if status != "pending_review" || reason != "" || source.amountMinor <= 0 ||
		!validDate(source.periodStart) || !validDate(source.periodEnd) || !validDate(source.reportedDue) ||
		source.periodStart > source.periodEnd || source.periodEnd > todayOn ||
		source.periodEnd < today.AddDate(0, 0, -45).Format(time.DateOnly) ||
		source.reportedDue < todayOn || source.reportedDue < source.periodEnd {
		return nil
	}
	confirmed := false
	for _, item := range items {
		if item.StatementOn > source.periodEnd {
			return nil
		}
		if item.StatementOn < source.periodEnd {
			continue
		}
		if !statementSummaryReady(item) || item.DueOn != source.reportedDue ||
			int64(*item.AmountDue) != source.amountMinor ||
			(item.PeriodStart != "" && item.PeriodStart != source.periodStart) {
			return nil
		}
		confirmed = true
	}
	if !confirmed {
		return nil
	}
	link, err := a.loadPlaceholderLink(ctx, tx, p.HouseholdID, source.statementID)
	if err != nil || link.found {
		return err
	}
	account, err := loadActiveAccount(ctx, tx, p.HouseholdID, accountID)
	if err != nil {
		return err
	}
	charge, err := a.statementCycleCharge(ctx, tx, p.HouseholdID, account, source)
	if err != nil || charge != 0 {
		return err
	}
	// The bank amount is the total due. A pre-existing balance may already
	// cover some of it, and a payment since closing may have settled it.
	balance, err := db.Balance(ctx, tx, p.HouseholdID, account.Code)
	if err != nil || balance != 0 {
		return err
	}
	var repayment bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM transactions WHERE household_id=? AND to_account_id=?
		  AND status='posted' AND type='transfer' AND occurred_on>=?
	)`, p.HouseholdID, accountID, source.periodEnd).Scan(&repayment); err != nil || repayment {
		return err
	}
	_, err = a.saveStatementPlaceholder(ctx, tx, p, accountID, source, source.reportedDue,
		newID("tx"), newID("je"), placeholderKey(source.statementID))
	return err
}
