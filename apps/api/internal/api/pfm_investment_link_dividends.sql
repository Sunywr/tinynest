UPDATE investment_history history
JOIN pfm.account_account source ON source.id=history.source_id
JOIN pfm.account_invest investment ON investment.id=source.invest_id
 AND investment.owner_id_id=source.owner_id_id AND investment.invest_type_id=1
JOIN pfm_sync_households sync ON sync.household_id=history.household_id AND sync.enabled=1
JOIN pfm_sync_bindings binding ON binding.household_id=history.household_id
 AND binding.kind='member' AND binding.pfm_id=source.owner_id_id
JOIN investment_accounts account ON account.household_id=history.household_id
 AND account.id=history.account_id AND account.owner_member_id=binding.local_id
-- Preserve the PFM position identity even when no local holding was imported.
SET history.dividend_holding_id=CONCAT('pfm-holding-',investment.id),
    history.note=CONCAT_WS(' · ',NULLIF(investment.code,''),NULLIF(history.note,''))
WHERE history.kind='security' AND history.amount_minor>0
  AND source.historical_parent_id IS NULL
  AND (
    source.description='分红'
    OR EXISTS (
      SELECT 1 FROM pfm.account_accountlabel link
      JOIN pfm.account_label label ON label.id=link.label_id_id
      WHERE link.account_id_id=source.id AND label.name='分红'
    )
    OR EXISTS (
      SELECT 1 FROM pfm.stock_dividend_alert event
      WHERE event.matched_account_id=source.id AND event.invest_id=investment.id
    )
  );
