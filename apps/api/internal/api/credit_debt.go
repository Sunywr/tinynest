package api

import (
	"context"
	"database/sql"
	"sort"
	"time"

	"tinynest/api/internal/db"
	"tinynest/api/internal/ledger"
	"tinynest/api/internal/money"
)

// creditDebtPlanResponse is the read-only projection returned by
// GET /accounts?include=credit_debt. It is derived from journal lines plus the
// currently active business transactions; no statement rows are stored and no
// ledger entry is written.
type creditDebtPlanResponse struct {
	CashFlow           cashFlowTrend    `json:"cash_flow"`
	Today              string           `json:"today"`
	Payday             *int64           `json:"payday"`
	NextPayday         *string          `json:"next_payday"`
	DaysUntilPayday    *int64           `json:"days_until_payday"`
	Complete           bool             `json:"complete"`
	UnconfiguredCards  int              `json:"unconfigured_cards"`
	CashAvailableMinor int64            `json:"cash_available_minor"`
	CashNeededMinor    *int64           `json:"cash_needed_minor"`
	CashGapMinor       *int64           `json:"cash_gap_minor"`
	TotalDebtMinor     int64            `json:"total_debt_minor"`
	OverdueMinor       int64            `json:"overdue_minor"`
	UnbilledMinor      int64            `json:"unbilled_minor"`
	Cards              []creditDebtCard `json:"cards"`
}

type creditRepaymentBill struct {
	StartOn     string `json:"start_on"`
	EndOn       string `json:"end_on"`
	DueOn       string `json:"due_on"`
	AmountMinor int64  `json:"amount_minor"`
}

type creditDebtCard struct {
	Bills               []creditRepaymentBill `json:"bills"`
	OldestOverdueOn     *string               `json:"oldest_overdue_on"`
	UnverifiedDebtMinor int64                 `json:"unverified_debt_minor"`
	AccountID           string                `json:"account_id"`
	Name                string                `json:"name"`
	Status              string                `json:"status"`
	Configured          bool                  `json:"configured"`
	StatementDay        *int64                `json:"statement_day"`
	DueDay              *int64                `json:"due_day"`
	TotalDebtMinor      int64                 `json:"total_debt_minor"`
	UnbilledMinor       int64                 `json:"unbilled_minor"`
	OverdueMinor        int64                 `json:"overdue_minor"`
	CreditBalanceMinor  int64                 `json:"credit_balance_minor"`
	CashNeededMinor     *int64                `json:"cash_needed_minor"`
	NextDueOn           *string               `json:"next_due_on"`
	NextDueMinor        int64                 `json:"next_due_minor"`
	NextDuePeriodStart  *string               `json:"next_due_period_start_on"`
	NextDuePeriodEnd    *string               `json:"next_due_period_end_on"`
	CurrentCycle        *creditCycle          `json:"current_cycle"`
}

type creditCycle struct {
	StartOn string `json:"start_on"`
	EndOn   string `json:"end_on"`
	DueOn   string `json:"due_on"`
}

type creditCardState struct {
	ownerMemberID string
	id            string
	name          string
	status        string
	statementDay  int
	dueDay        int
	configured    bool
	charges       []creditCharge
	reductions    money.Minor
	payments      []creditCharge
}

type creditCharge struct {
	repaymentPeriodEnd string
	historyAdjustment  bool
	importedHistory    bool
	bankStatement      bool
	placeholder        bool
	amount             money.Minor
	occurredOn         time.Time
	periodStart        time.Time
	periodEnd          time.Time
	dueOn              time.Time
}

type creditDueBucket struct {
	unverifiedAmount money.Minor
	unbilledAmount   money.Minor
	dueOn            time.Time
	periodStart      time.Time
	periodEnd        time.Time
	amount           money.Minor
}

// creditDebtPlan builds the household credit-card repayment plan for the
// authenticated user's next payday. All queries are household-scoped in SQL.
func (a *API) creditDebtPlan(ctx context.Context, householdID, userID string, now time.Time) (creditDebtPlanResponse, error) {
	today := dateOnly(now)
	todayText := today.Format("2006-01-02")

	var payday sql.NullInt64
	if err := a.DB.QueryRowContext(ctx,
		`SELECT payday FROM users WHERE id=? AND household_id=?`, userID, householdID).Scan(&payday); err != nil {
		return creditDebtPlanResponse{}, err
	}
	validPayday := payday.Valid && payday.Int64 >= 1 && payday.Int64 <= 31

	cards, order, err := loadCreditCards(ctx, a.DB, householdID)
	if err != nil {
		return creditDebtPlanResponse{}, err
	}
	if err := loadCreditEvents(ctx, a.DB, householdID, todayText, cards); err != nil {
		return creditDebtPlanResponse{}, err
	}

	forecasts, err := loadStatementForecasts(ctx, a.DB, householdID, todayText)
	if err != nil {
		return creditDebtPlanResponse{}, err
	}
	var cashAvailable int64
	if err := a.DB.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(balance_minor),0)
		FROM (
			SELECT SUM(l.debit_minor-l.credit_minor) AS balance_minor
			FROM accounts a
			JOIN journal_lines l ON l.account_code=a.ledger_code
			JOIN journal_entries e ON e.id=l.entry_id AND e.household_id=a.household_id
			WHERE a.household_id=? AND a.kind='cash' AND a.status='active' AND e.occurred_on<=?
			GROUP BY a.id
			HAVING SUM(l.debit_minor-l.credit_minor)>0
		) available`,
		householdID, todayText).Scan(&cashAvailable); err != nil {
		return creditDebtPlanResponse{}, err
	}

	horizon, paydays, err := a.cashFlowPaydays(ctx, householdID, userID, today)
	if err != nil {
		return creditDebtPlanResponse{}, err
	}

	out := creditDebtPlanResponse{
		Today:              todayText,
		CashAvailableMinor: cashAvailable,
		Cards:              []creditDebtCard{},
	}
	var nextPayday time.Time
	if validPayday {
		p := payday.Int64
		out.Payday = &p
		nextPayday = nextPaydayAfter(today, int(p))
		nextText := nextPayday.Format("2006-01-02")
		days := int64(nextPayday.Sub(today).Hours() / 24)
		out.NextPayday = &nextText
		out.DaysUntilPayday = &days
	}

	var dues []cashDue
	var totalNeeded int64
	var configuredCount int
	for _, id := range order {
		card := cards[id]
		bill, hasBankStatement := forecasts[id]
		if hasBankStatement {
			useBankDeadline(card, bill)
		}
		buckets, unbilled, overdue, total, creditBalance := allocateCreditDebt(card, today)
		var unverified money.Minor
		var oldestOverdueOn *string
		for _, bucket := range buckets {
			unverified += bucket.unverifiedAmount
			if oldestOverdueOn == nil && bucket.dueOn.Before(today) && bucket.amount > bucket.unverifiedAmount {
				on := bucket.dueOn.Format(time.DateOnly)
				oldestOverdueOn = &on
			}
		}
		if hasBankStatement {
			projected := forecastCreditCard(card, bill)
			buckets, _, _, _, _ = allocateCreditDebt(&projected, today)
		}

		for _, bucket := range buckets {
			if bucket.dueOn.Before(today) {
				continue
			}
			dueOn := bucket.dueOn.Format(time.DateOnly)
			known := bucket.amount - bucket.unbilledAmount
			if known > 0 {
				dues = append(dues, cashDue{
					Name: card.name, OwnerMemberID: card.ownerMemberID, On: dueOn, AmountMinor: int64(known),
				})
			}
			if bucket.unbilledAmount > 0 {
				dues = append(dues, cashDue{
					Name: card.name, OwnerMemberID: card.ownerMemberID, On: dueOn,
					AmountMinor: int64(bucket.unbilledAmount), Unbilled: true,
				})
				if bucket.dueOn.After(horizon) {
					horizon = bucket.dueOn
				}
			}
		}
		row := creditDebtCard{
			AccountID:           card.id,
			Bills:               payableCreditBills(buckets, today),
			Name:                card.name,
			Status:              card.status,
			Configured:          card.configured,
			TotalDebtMinor:      int64(total),
			UnbilledMinor:       int64(unbilled),
			OverdueMinor:        int64(overdue),
			UnverifiedDebtMinor: int64(unverified),
			OldestOverdueOn:     oldestOverdueOn,
			CreditBalanceMinor:  int64(creditBalance),
		}
		if card.configured {
			s, d := int64(card.statementDay), int64(card.dueDay)
			row.StatementDay, row.DueDay = &s, &d
			cycle := cycleFor(today, card.statementDay, card.dueDay)
			row.CurrentCycle = &creditCycle{
				StartOn: cycle.start.Format("2006-01-02"),
				EndOn:   cycle.end.Format("2006-01-02"),
				DueOn:   cycle.due.Format("2006-01-02"),
			}
		}
		if card.configured || hasBankStatement {
			if next, ok := firstFutureBucket(buckets, today); ok {
				dueText := next.dueOn.Format("2006-01-02")
				startText := next.periodStart.Format("2006-01-02")
				endText := next.periodEnd.Format("2006-01-02")
				row.NextDueOn = &dueText
				row.NextDueMinor = int64(next.amount)
				row.NextDuePeriodStart = &startText
				row.NextDuePeriodEnd = &endText
			}
			configuredCount++
			if validPayday {
				needed := neededBefore(buckets, today, nextPayday)
				row.CashNeededMinor = &needed
				totalNeeded += needed
			}
		}
		out.TotalDebtMinor += row.TotalDebtMinor
		out.OverdueMinor += row.OverdueMinor
		out.UnbilledMinor += row.UnbilledMinor
		out.Cards = append(out.Cards, row)
	}

	out.UnconfiguredCards = len(order) - configuredCount
	out.Complete = validPayday && out.UnconfiguredCards == 0
	if validPayday && configuredCount > 0 {
		needed := totalNeeded
		out.CashNeededMinor = &needed
		gap := needed - cashAvailable
		if gap < 0 {
			gap = 0
		}
		out.CashGapMinor = &gap
	}
	out.CashFlow, err = a.cashFlowHistory(ctx, householdID, today, horizon)
	if err != nil {
		return creditDebtPlanResponse{}, err
	}
	out.CashFlow.Paydays = paydays
	scheduled, err := a.cashScheduledDues(ctx, householdID, today, horizon)
	if err != nil {
		return creditDebtPlanResponse{}, err
	}
	dues = append(dues, scheduled...)
	sort.SliceStable(dues, func(i, j int) bool {
		if dues[i].On == dues[j].On {
			return dues[i].Name < dues[j].Name
		}
		return dues[i].On < dues[j].On
	})
	for _, due := range dues {
		if due.On <= out.CashFlow.EndOn {
			out.CashFlow.Dues = append(out.CashFlow.Dues, due)
		}
	}
	return out, nil
}

// loadCreditCards returns every non-deleted credit account, preserving creation
// order for a stable UI. Cards without events still appear so the user can see
// the current cycle or discover missing configuration.
func loadCreditCards(ctx context.Context, q db.Queryer, householdID string) (map[string]*creditCardState, []string, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id,name,status,statement_day,due_day,COALESCE(owner_member_id, '')
		FROM accounts
		WHERE household_id=? AND kind='credit' AND status<>'deleted'
		ORDER BY created_at,id`, householdID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	cards := map[string]*creditCardState{}
	order := []string{}
	for rows.Next() {
		var id, name, status, ownerMemberID string
		var statementDay, dueDay sql.NullInt64
		if err := rows.Scan(&id, &name, &status, &statementDay, &dueDay, &ownerMemberID); err != nil {
			return nil, nil, err
		}
		card := &creditCardState{id: id, name: name, status: status, ownerMemberID: ownerMemberID}
		if statementDay.Valid && dueDay.Valid &&
			statementDay.Int64 >= 1 && statementDay.Int64 <= 31 &&
			dueDay.Int64 >= 1 && dueDay.Int64 <= 31 {
			card.configured = true
			card.statementDay = int(statementDay.Int64)
			card.dueDay = int(dueDay.Int64)
		}
		cards[id] = card
		order = append(order, id)
	}
	return cards, order, rows.Err()
}

// loadCreditEvents reads only the events that still represent current business
// intent:
//   - a posted credit-card expense (transaction type=expense, posted),
//   - a posted cash -> credit repayment (transaction type=transfer, posted),
//   - an opening liability entry,
//   - a 待补明细 placeholder posted for a stored bank summary.
//
// Reversed/deleted/corrected originals and reversal entries are excluded; their
// net effect is already zero on the ledger and they must not be scheduled twice.
//
// Ordinary charges are cut off at today because a charge the ledger dates in the
// future is not part of the balance owed yet. A 待补明细 placeholder is the one
// exception: it is deliberately dated at the repayment deadline, which can still
// lie ahead, and reserving it is the whole point. Its period and deadline are
// therefore read from the stored bank summary instead of the card's cycle grid, so
// the amount bills for the cycle it actually covers rather than the one the
// deadline date happens to fall in.
func loadCreditEvents(ctx context.Context, q db.Queryer, householdID, today string, cards map[string]*creditCardState) error {
	rows, err := q.QueryContext(ctx, `
		SELECT a.id,e.occurred_on,e.biz_type,
		       COALESCE(SUM(l.credit_minor-l.debit_minor),0) AS delta_minor,
		       MAX(p.period_start_on) AS placeholder_period_start,
		       MAX(p.period_end_on) AS placeholder_period_end,
		       MAX(p.due_on) AS placeholder_due_on,
 MAX(CASE WHEN l.memo LIKE 'bill:%' THEN SUBSTR(l.memo,6,10) END) AS repayment_end,
		       MAX(CASE WHEN t.id LIKE 'pfm-tx-%' OR (t.type='expense' AND t.created_by='pfm-sync') THEN 1 ELSE 0 END) AS imported_history
		FROM accounts a
		JOIN journal_lines l ON l.account_code=a.ledger_code
		JOIN journal_entries e ON e.id=l.entry_id AND e.household_id=a.household_id
		LEFT JOIN transactions t ON t.id=e.biz_id AND t.household_id=e.household_id
		LEFT JOIN statement_placeholders p ON p.household_id=t.household_id AND p.transaction_id=t.id
		WHERE a.household_id=? AND a.kind='credit' AND a.status<>'deleted'
		  AND e.status='posted' AND e.reversal_of IS NULL
		  AND (
		    (e.biz_type='opening_liability' AND e.occurred_on<=?)
		    OR (e.biz_type='credit_history_adjustment' AND e.occurred_on<=? AND NOT EXISTS (
		      SELECT 1 FROM journal_entries reversed WHERE reversed.household_id=e.household_id
		        AND reversed.reversal_of=e.id
		    ))
		    OR (t.status='posted' AND (
		      (e.biz_type='expense' AND t.type='expense' AND t.account_id=a.id
		       AND (p.statement_id IS NOT NULL OR e.occurred_on<=?))
		      OR (e.biz_type='income' AND t.type='income' AND t.account_id=a.id AND e.occurred_on<=?)
		      OR (e.biz_type='credit_repayment' AND t.type='transfer' AND t.to_account_id=a.id)
		    ))
		  )
		GROUP BY a.id,e.id,e.occurred_on,e.biz_type
		ORDER BY a.id,e.occurred_on,MIN(e.created_at),e.id`, householdID, today, today, today, today)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var accountID, occurredOn, bizType string
		var delta int64
		var importedHistory bool
		var placeholderStart, placeholderEnd, placeholderDue, repaymentEnd sql.NullString
		if err := rows.Scan(&accountID, &occurredOn, &bizType, &delta,
			&placeholderStart, &placeholderEnd, &placeholderDue, &repaymentEnd, &importedHistory); err != nil {
			return err
		}
		card := cards[accountID]
		if card == nil || delta == 0 {
			continue
		}
		on, err := time.Parse("2006-01-02", occurredOn)
		if err != nil {
			return err
		}
		if delta > 0 {
			charge := creditCharge{amount: money.Minor(delta), occurredOn: on, placeholder: placeholderEnd.Valid, importedHistory: importedHistory}
			switch {
			case placeholderEnd.Valid:
				if charge.periodEnd, err = time.Parse("2006-01-02", placeholderEnd.String); err != nil {
					return err
				}
				charge.periodStart = charge.periodEnd
				if placeholderStart.Valid {
					if charge.periodStart, err = time.Parse("2006-01-02", placeholderStart.String); err != nil {
						return err
					}
				}
				if charge.dueOn, err = time.Parse("2006-01-02", placeholderDue.String); err != nil {
					return err
				}
			case !card.configured:
				// No cycle grid to schedule against: the debt is real but its dates are
				// unknown, so only the total and any credit balance are meaningful.
			case bizType == "opening_liability":
				// Opening debt is already billed as of the account's opening date:
				// assign it to the most recent statement close on/before that date.
				end := previousStatementCloseOnOrBefore(on, card.statementDay)
				charge.periodEnd = end
				charge.periodStart = previousStatementClose(end, card.statementDay).AddDate(0, 0, 1)
				charge.dueOn = dueAfter(end, card.dueDay)
			default:
				cycle := cycleFor(on, card.statementDay, card.dueDay)
				charge.periodStart, charge.periodEnd, charge.dueOn = cycle.start, cycle.end, cycle.due
			}
			card.charges = append(card.charges, charge)
		} else {
			card.reductions += money.Minor(-delta)
			card.payments = append(card.payments, creditCharge{
				amount: money.Minor(-delta), occurredOn: on, importedHistory: importedHistory,
				historyAdjustment: bizType == ledger.BizCreditHistoryAdjustment, repaymentPeriodEnd: repaymentEnd.String,
			})
		}
	}
	return rows.Err()
}

// allocateCreditDebt applies repayments to charges ordered by due date and
// returns the outstanding buckets plus the aggregate views used by the API.
// When a card is not configured there are no dates to schedule; only the debt
// total and any credit balance are still meaningful.
func allocateCreditDebt(card *creditCardState, today time.Time) (buckets []creditDueBucket, unbilled, overdue, total, creditBalance money.Minor) {
	if !card.configured {
		total = totalCharges(card) - card.reductions
		if total < 0 {
			creditBalance = -total
			total = 0
		}
		return nil, 0, 0, total, creditBalance
	}
	sort.SliceStable(card.charges, func(i, j int) bool {
		if !card.charges[i].dueOn.Equal(card.charges[j].dueOn) {
			return card.charges[i].dueOn.Before(card.charges[j].dueOn)
		}
		return card.charges[i].occurredOn.Before(card.charges[j].occurredOn)
	})
	outstandingCharges := append([]creditCharge(nil), card.charges...)
	creditBalance = allocateCreditPayments(outstandingCharges, card.payments, card.reductions)
	for _, charge := range outstandingCharges {
		outstanding := charge.amount
		if outstanding <= 0 {
			continue
		}
		total += outstanding
		if charge.periodEnd.After(today) {
			unbilled += outstanding
		}
		var estimated money.Minor
		if charge.periodEnd.After(today) && !charge.placeholder && !charge.bankStatement {
			estimated = outstanding
		}
		// Historical imports can lack earlier settlements. Keep their residual
		// balances visible, but an inferred past date cannot establish arrears.
		var unverified money.Minor
		if charge.importedHistory && !charge.placeholder && charge.dueOn.Before(today) {
			unverified = outstanding
		}
		found := false
		for i := range buckets {
			if buckets[i].dueOn.Equal(charge.dueOn) && buckets[i].periodEnd.Equal(charge.periodEnd) {
				buckets[i].amount += outstanding
				buckets[i].unbilledAmount += estimated
				buckets[i].unverifiedAmount += unverified
				found = true
				break
			}
		}
		if !found {
			buckets = append(buckets, creditDueBucket{
				dueOn:            charge.dueOn,
				periodStart:      charge.periodStart,
				periodEnd:        charge.periodEnd,
				amount:           outstanding,
				unbilledAmount:   estimated,
				unverifiedAmount: unverified,
			})
		}
	}
	for _, bucket := range buckets {
		if bucket.dueOn.Before(today) {
			overdue += bucket.amount - bucket.unverifiedAmount
		}
	}
	return buckets, unbilled, overdue, total, creditBalance
}

// Historical settlements preserve the imported FIFO. For a newer payment,
// settle scheduled balances first and apply any excess to unverified history.
// Use the payment date so a settled bill stays settled after midnight.
func allocateCreditPayments(charges, payments []creditCharge, reductions money.Minor) money.Minor {
	unattributed := reductions
	var credit money.Minor
	for _, payment := range payments {
		unattributed -= payment.amount
		left := payment.amount
		if payment.historyAdjustment {
			for i := range charges {
				charge := &charges[i]
				if charge.importedHistory && !charge.placeholder && charge.dueOn.Before(payment.occurredOn) {
					offset := min(charge.amount, left)
					charge.amount -= offset
					left -= offset
				}
				if left == 0 {
					break
				}
			}
			continue
		}
		if payment.repaymentPeriodEnd != "" {
			for i := range charges {
				charge := &charges[i]
				if charge.periodEnd.Format(time.DateOnly) == payment.repaymentPeriodEnd {
					offset := min(charge.amount, left)
					charge.amount -= offset
					left -= offset
				}
			}
		}
		if !payment.importedHistory {
			left = applyCreditPayment(charges, left, payment.occurredOn)
		}
		credit += applyCreditPayment(charges, left, time.Time{})
	}
	return applyCreditPayment(charges, credit+unattributed, time.Time{})
}

func applyCreditPayment(charges []creditCharge, amount money.Minor, skipUnverifiedBefore time.Time) money.Minor {
	for i := range charges {
		if amount == 0 {
			break
		}
		charge := &charges[i]
		if charge.importedHistory && !charge.placeholder && charge.dueOn.Before(skipUnverifiedBefore) {
			continue
		}
		offset := min(charge.amount, amount)
		charge.amount -= offset
		amount -= offset
	}
	return amount
}

func payableCreditBills(buckets []creditDueBucket, today time.Time) []creditRepaymentBill {
	bills := []creditRepaymentBill{}
	for _, bucket := range buckets {
		amount := bucket.amount - bucket.unbilledAmount - bucket.unverifiedAmount
		if amount <= 0 || bucket.periodEnd.After(today) {
			continue
		}
		bills = append(bills, creditRepaymentBill{
			StartOn: bucket.periodStart.Format(time.DateOnly), EndOn: bucket.periodEnd.Format(time.DateOnly),
			DueOn: bucket.dueOn.Format(time.DateOnly), AmountMinor: int64(amount),
		})
	}
	return bills
}

func totalCharges(card *creditCardState) money.Minor {
	var total money.Minor
	for _, charge := range card.charges {
		total += charge.amount
	}
	return total
}

// neededBefore sums unpaid bills due from today through the next payday.
func neededBefore(buckets []creditDueBucket, today, nextPayday time.Time) int64 {
	var total int64
	for _, bucket := range buckets {
		if !bucket.dueOn.Before(today) && !bucket.dueOn.After(nextPayday) {
			total += int64(bucket.amount)
		}
	}
	return total
}

func firstFutureBucket(buckets []creditDueBucket, today time.Time) (creditDueBucket, bool) {
	for _, bucket := range buckets {
		if !bucket.dueOn.Before(today) {
			return bucket, true
		}
	}
	return creditDueBucket{}, false
}

// --- date helpers -----------------------------------------------------------

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func clampDay(year int, month time.Month, day int) time.Time {
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if day > last {
		day = last
	}
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// statementCloseOnOrAfter is the first configured statement day on/after on.
// A charge made on the statement day belongs to that day's close.
func statementCloseOnOrAfter(on time.Time, day int) time.Time {
	close := clampDay(on.Year(), on.Month(), day)
	if close.Before(on) {
		close = clampDay(on.Year(), on.Month()+1, day)
	}
	return close
}

func previousStatementClose(end time.Time, day int) time.Time {
	return clampDay(end.Year(), end.Month()-1, day)
}

func previousStatementCloseOnOrBefore(on time.Time, day int) time.Time {
	close := clampDay(on.Year(), on.Month(), day)
	if close.After(on) {
		close = clampDay(on.Year(), on.Month()-1, day)
	}
	return close
}

// dueAfter is the first configured due day strictly after the statement close.
// If the configured due day is the same as (or earlier than) the close day, the
// repayment falls into the following month.
func dueAfter(close time.Time, day int) time.Time {
	due := clampDay(close.Year(), close.Month(), day)
	if !due.After(close) {
		due = clampDay(close.Year(), close.Month()+1, day)
	}
	return due
}

type creditCycleDates struct {
	start time.Time
	end   time.Time
	due   time.Time
}

func cycleFor(on time.Time, statementDay, dueDay int) creditCycleDates {
	end := statementCloseOnOrAfter(on, statementDay)
	start := previousStatementClose(end, statementDay).AddDate(0, 0, 1)
	return creditCycleDates{start: start, end: end, due: dueAfter(end, dueDay)}
}

// nextPaydayAfter returns the first configured payday strictly after today.
// Month-end days (28/29/30/31) are clamped to the real length of each month.
func nextPaydayAfter(today time.Time, payday int) time.Time {
	for offset := 0; ; offset++ {
		month := time.Date(today.Year(), today.Month()+time.Month(offset), 1, 0, 0, 0, 0, time.UTC)
		candidate := clampDay(month.Year(), month.Month(), payday)
		if candidate.After(today) {
			return candidate
		}
	}
}
