package api

import "testing"

func TestInvestmentNetCost(t *testing.T) {
	position := investmentPosition{}
	steps := []struct {
		change investmentChange
		want   investmentPosition
		cash   int64
	}{
		{investmentChange{action: "open", quantityMicros: 100_000_000, amountMinor: 100_000}, investmentPosition{100_000_000, 100_000}, -100_000},
		{investmentChange{action: "sell", quantityMicros: 50_000_000, amountMinor: 60_000}, investmentPosition{50_000_000, 40_000}, 60_000},
		{investmentChange{action: "dividend", amountMinor: 1_000}, investmentPosition{50_000_000, 39_000}, 1_000},
		{investmentChange{action: "dividend_tax", amountMinor: 200}, investmentPosition{50_000_000, 39_200}, -200},
		{investmentChange{action: "break_even", breakEvenMicros: 8_000_000}, investmentPosition{50_000_000, 40_000}, 0},
		{investmentChange{action: "buy", quantityMicros: 10_000_000, amountMinor: 11_000}, investmentPosition{60_000_000, 51_000}, -11_000},
		{investmentChange{action: "close", amountMinor: 60_000}, investmentPosition{0, -9_000}, 60_000},
	}
	for _, step := range steps {
		got, cash, err := position.apply(step.change)
		if err != nil || got != step.want || cash != step.cash {
			t.Fatalf("%s: position=%+v cash=%d err=%v, want %+v and %d", step.change.action, got, cash, err, step.want, step.cash)
		}
		position = got
	}
}

func TestInvestmentSellCannotClosePosition(t *testing.T) {
	position := investmentPosition{quantityMicros: 2_000_000, netCostMinor: 500}
	change := investmentChange{action: "sell", quantityMicros: 2_000_000, amountMinor: 500}
	if _, _, err := position.apply(change); err == nil {
		t.Fatal("selling the entire position must use close")
	}
}
