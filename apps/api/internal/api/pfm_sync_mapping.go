package api

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

var errPFMSyncUnmapped = errors.New("同步缺少账户、分类或成员映射")
var errPFMSyncUnsupported = errors.New("该流水类型超出双写范围")

type pfmPosting struct {
	RowID               int64   `json:"row_id"`
	OwnerID             int64   `json:"owner_id"`
	OccurredOn          string  `json:"occurred_on"`
	CategoryID          int64   `json:"category_id"`
	IncomeMinor         int64   `json:"income_minor"`
	ExpenseMinor        int64   `json:"expense_minor"`
	CashID              *int64  `json:"cash_account_id"`
	CardID              *int64  `json:"credit_card_id"`
	DebtID              *int64  `json:"debt_id"`
	OldDebtID           *int64  `json:"old_debt_id"`
	DebtBeforeStatus    *int    `json:"debt_before_status"`
	DebtBeforeAmount    *string `json:"debt_before_amount"`
	DebtBeforeRemaining *int64  `json:"debt_before_remaining"`
	TransferID          *string `json:"transfer_id"`
	OldTransferID       *string `json:"old_transfer_id"`
	Description         *string `json:"description"`
	Remark              *string `json:"remark"`
	Special             bool    `json:"special"`
}

func fromPFMBinding(ctx context.Context, tx *sql.Tx, household, kind string, remoteID int64) (*string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT local_id FROM pfm_sync_bindings
		WHERE household_id=? AND kind=? AND pfm_id=?`, household, kind, remoteID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errPFMSyncUnmapped
	}
	return &id, err
}

func toPFMBinding(ctx context.Context, tx *sql.Tx, household, kind string, localID *string) (int64, error) {
	if localID == nil {
		return 0, errPFMSyncUnmapped
	}
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT pfm_id FROM pfm_sync_bindings
		WHERE household_id=? AND kind=? AND local_id=?`, household, kind, *localID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errPFMSyncUnmapped
	}
	return id, err
}

func (posting pfmPosting) ordinaryEvent(ctx context.Context, tx *sql.Tx, household string) (pfmLedgerEvent, error) {
	event := pfmLedgerEvent{Currency: "CNY", OccurredOn: posting.OccurredOn}
	if posting.Special || posting.DebtID != nil || posting.TransferID != nil {
		return event, errPFMSyncUnsupported
	}
	switch {
	case posting.IncomeMinor > 0 && posting.ExpenseMinor == 0:
		event.Type, event.AmountMinor = "income", posting.IncomeMinor
	case posting.ExpenseMinor > 0 && posting.IncomeMinor == 0:
		event.Type, event.AmountMinor = "expense", posting.ExpenseMinor
	default:
		return event, errPFMSyncUnsupported
	}
	var err error
	switch {
	case posting.CashID != nil && posting.CardID == nil:
		event.AccountID, err = fromPFMBinding(ctx, tx, household, "cash", *posting.CashID)
	case posting.CardID != nil && posting.CashID == nil && event.Type == "expense":
		event.AccountID, err = fromPFMBinding(ctx, tx, household, "credit", *posting.CardID)
	default:
		return event, errPFMSyncUnsupported
	}
	if err != nil {
		return event, err
	}
	event.MemberID, err = fromPFMBinding(ctx, tx, household, "member", posting.OwnerID)
	if err != nil {
		return event, err
	}
	event.CategoryID, err = fromPFMBinding(ctx, tx, household, event.Type+"_category", posting.CategoryID)
	if err != nil {
		return event, err
	}
	event.Note = posting.Description
	if remark := derefString(posting.Remark); remark != "" {
		note := derefString(posting.Description)
		if note != "" {
			note += " · "
		}
		note += remark
		event.Note = &note
	}
	return event, nil
}

func (posting pfmPosting) repaymentEvent(ctx context.Context, tx *sql.Tx, household string) (pfmLedgerEvent, error) {
	event := pfmLedgerEvent{Type: "transfer", Currency: "CNY", OccurredOn: posting.OccurredOn, AmountMinor: posting.ExpenseMinor}
	if posting.Special || posting.ExpenseMinor <= 0 || posting.IncomeMinor != 0 || posting.TransferID != nil {
		return event, errPFMSyncUnsupported
	}
	var card sql.NullInt64
	var name string
	err := tx.QueryRowContext(ctx, `SELECT d.credit_card_id,LOWER(COALESCE(c.name,''))
		FROM pfm.account_debt d CROSS JOIN pfm.account_category c
		WHERE d.id=? AND d.owner_id_id=? AND c.id=?`,
		posting.DebtID, posting.OwnerID, posting.CategoryID).Scan(&card, &name)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !card.Valid) {
		return event, errPFMSyncUnsupported
	}
	if err != nil {
		return event, err
	}
	switch name {
	case "early_loan_repayment", "credit_card", "creditcard", "credit_card_repayment":
	default:
		return event, errPFMSyncUnsupported
	}
	if posting.CardID != nil && *posting.CardID != card.Int64 {
		return event, errPFMSyncConflict
	}
	remark := derefString(posting.Remark)
	if _, discount, found := strings.Cut(remark, "现金减免 "); found {
		if discount, _, _ := strings.Cut(discount, "；"); discount != "0.00" {
			return event, errPFMSyncUnsupported
		}
	}
	if discount, found := strings.CutPrefix(remark, "优惠券抵扣 "); found && discount != "0.00" {
		return event, errPFMSyncUnsupported
	}
	event.AccountID, err = fromPFMBinding(ctx, tx, household, "cash", *posting.CashID)
	if err != nil {
		return event, err
	}
	event.ToAccountID, err = fromPFMBinding(ctx, tx, household, "credit", card.Int64)
	if err != nil {
		return event, err
	}
	event.MemberID, err = fromPFMBinding(ctx, tx, household, "member", posting.OwnerID)
	event.Note = posting.Description
	return event, err
}
