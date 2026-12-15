package refill

import (
	"fmt"
	"sort"
)

// LoyaltyRules is the pharmacy's own points scheme. Every figure is a whole
// number of points and nothing here ever divides a points total, so a balance
// is exact however many fills it is made of. Points are not money and are never
// converted to money by this tool.
type LoyaltyRules struct {
	// Enabled turns the scheme off entirely for a pharmacy that does not run
	// one. The worklist and the run-out dates do not depend on it.
	Enabled bool `json:"enabled"`
	// PointsPerFill is awarded for each fill, whatever it cost.
	PointsPerFill int `json:"pointsPerFill"`
	// PointsPerUnit is awarded per whole major currency unit of the fill — per
	// rupee, per peso. The paise or centavos of a fill are dropped by integer
	// division rather than accumulated, so no fraction of a point exists
	// anywhere.
	PointsPerUnit int `json:"pointsPerUnit"`
	// OnTimeBonus is added when a repeat fill was collected while the previous
	// supply was still in hand, or on the day it ran out: the behaviour the
	// scheme is actually trying to encourage.
	OnTimeBonus int `json:"onTimeBonus"`
}

// DefaultLoyalty is the scheme a fresh register starts with.
func DefaultLoyalty() LoyaltyRules {
	return LoyaltyRules{
		Enabled:       true,
		PointsPerFill: DefaultPointsPerFill,
		PointsPerUnit: DefaultPointsPerUnit,
		OnTimeBonus:   DefaultOnTimeBonus,
	}
}

// Validate refuses a scheme that cannot mean anything.
func (l LoyaltyRules) Validate() error {
	for _, rule := range []struct {
		label string
		value int
	}{
		{"points per fill", l.PointsPerFill},
		{"points per rupee or peso", l.PointsPerUnit},
		{"on-time bonus", l.OnTimeBonus},
	} {
		if rule.value < 0 {
			return fmt.Errorf("the %s cannot be negative", rule.label)
		}
		if rule.value > MaxPointsRule {
			return fmt.Errorf("the %s is larger than this tool will record (%d)", rule.label, MaxPointsRule)
		}
	}
	return nil
}

// Award is the points one fill earns. Everything is integer: the price is in
// minor units and is divided down to whole major units before it is multiplied,
// so there is no rounding step and no fraction to lose.
func (l LoyaltyRules) Award(priceMinor int64, onTime bool) PointsAward {
	if !l.Enabled {
		return PointsAward{}
	}
	out := PointsAward{Base: l.PointsPerFill}
	if priceMinor > 0 && l.PointsPerUnit > 0 {
		out.Spend = int(priceMinor/MinorPerMajor) * l.PointsPerUnit
	}
	if onTime {
		out.OnTime = l.OnTimeBonus
	}
	out.Total = out.Base + out.Spend + out.OnTime
	return out
}

// PointsAward is one fill's points, broken out so the pharmacist can tell a
// patient where the number came from.
type PointsAward struct {
	Base   int `json:"base"`
	Spend  int `json:"spend"`
	OnTime int `json:"onTime"`
	Total  int `json:"total"`
}

// LedgerRow is one fill's line in a patient's points statement.
type LedgerRow struct {
	FillID      string      `json:"fillId"`
	DispensedOn Date        `json:"dispensedOn"`
	Item        string      `json:"item"`
	PriceMinor  int64       `json:"priceMinor"`
	OnTime      bool        `json:"onTime"`
	Award       PointsAward `json:"award"`
	Balance     int         `json:"balance"`
}

// Statement turns a patient's covered fills into a points statement with a
// running balance. The rows come in the order they were dispensed, because a
// patient reading their own statement reads it as a history.
func Statement(rows []Covered, rules LoyaltyRules) ([]LedgerRow, int) {
	ordered := make([]Covered, len(rows))
	copy(ordered, rows)
	sort.SliceStable(ordered, func(a, b int) bool {
		if ordered[a].DispensedOn != ordered[b].DispensedOn {
			return ordered[a].DispensedOn.Before(ordered[b].DispensedOn)
		}
		return ordered[a].FillID < ordered[b].FillID
	})

	out := make([]LedgerRow, 0, len(ordered))
	balance := 0
	for _, row := range ordered {
		price := row.PriceMinor
		award := rules.Award(price, row.OnTime)
		balance += award.Total
		out = append(out, LedgerRow{
			FillID:      row.FillID,
			DispensedOn: row.DispensedOn,
			Item:        row.Item.Label(),
			PriceMinor:  price,
			OnTime:      row.OnTime,
			Award:       award,
			Balance:     balance,
		})
	}
	return out, balance
}
