package api

import (
	"errors"
	"math/big"
)

type investmentPosition struct {
	quantityMicros int64
	netCostMinor   int64
}

type investmentChange struct {
	action          string
	quantityMicros  int64
	amountMinor     int64
	breakEvenMicros int64
}

// apply calculates the remaining position and the cash received (negative for payment).
func (p investmentPosition) apply(c investmentChange) (investmentPosition, int64, error) {
	invalid := errors.New("invalid investment operation")
	if c.amountMinor < 0 || c.quantityMicros < 0 || p.quantityMicros < 0 {
		return p, 0, invalid
	}
	next := p
	var cash int64
	switch c.action {
	case "open", "buy":
		if (p.quantityMicros == 0) != (c.action == "open") || c.quantityMicros == 0 || c.amountMinor == 0 {
			return p, 0, invalid
		}
		quantity := new(big.Int).Add(big.NewInt(p.quantityMicros), big.NewInt(c.quantityMicros))
		if !quantity.IsInt64() {
			return p, 0, invalid
		}
		next.quantityMicros = quantity.Int64()
		cash = -c.amountMinor
	case "sell":
		if c.quantityMicros == 0 || c.quantityMicros >= p.quantityMicros || c.amountMinor == 0 {
			return p, 0, invalid
		}
		next.quantityMicros -= c.quantityMicros
		cash = c.amountMinor
	case "close":
		if p.quantityMicros == 0 || c.quantityMicros != 0 {
			return p, 0, invalid
		}
		next.quantityMicros = 0
		cash = c.amountMinor
	case "dividend", "dividend_tax":
		if c.amountMinor == 0 || c.quantityMicros != 0 {
			return p, 0, invalid
		}
		cash = c.amountMinor
		if c.action == "dividend_tax" {
			cash = -cash
		}
	case "reconcile":
		if p.quantityMicros == 0 || c.quantityMicros == 0 {
			return p, 0, invalid
		}
		return investmentPosition{quantityMicros: c.quantityMicros, netCostMinor: c.amountMinor}, 0, nil
	case "break_even":
		if p.quantityMicros == 0 || c.amountMinor != 0 || c.quantityMicros != 0 {
			return p, 0, invalid
		}
		cost := new(big.Int).Mul(big.NewInt(p.quantityMicros), big.NewInt(c.breakEvenMicros))
		cost.Quo(cost, big.NewInt(10_000_000_000))
		if !cost.IsInt64() {
			return p, 0, invalid
		}
		next.netCostMinor = cost.Int64()
		return next, 0, nil
	default:
		return p, 0, invalid
	}
	cost := new(big.Int).Sub(big.NewInt(p.netCostMinor), big.NewInt(cash))
	if !cost.IsInt64() {
		return p, 0, invalid
	}
	next.netCostMinor = cost.Int64()
	return next, cash, nil
}
