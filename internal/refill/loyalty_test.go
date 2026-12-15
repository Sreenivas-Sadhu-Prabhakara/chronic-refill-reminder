package refill

import "testing"

// TestLoyaltyAwardIsWholeNumbers: points are a count, never a measurement. The
// paise and centavos of a fill are dropped by integer division and no fraction
// of a point exists anywhere, so a balance of a hundred fills is exact.
func TestLoyaltyAwardIsWholeNumbers(t *testing.T) {
	rules := DefaultLoyalty() // 10 a fill, 1 per rupee, 20 on time

	cases := []struct {
		name       string
		priceMinor int64
		onTime     bool
		want       PointsAward
	}{
		{"a 340 rupee fill, late", 34000, false, PointsAward{Base: 10, Spend: 340, Total: 350}},
		{"a 340 rupee fill, on time", 34000, true, PointsAward{Base: 10, Spend: 340, OnTime: 20, Total: 370}},
		// The 99 paise earn nothing rather than 0.99 of a point.
		{"the paise are dropped, not rounded", 34099, false, PointsAward{Base: 10, Spend: 340, Total: 350}},
		{"a free fill still earns the flat award", 0, false, PointsAward{Base: 10, Total: 10}},
		{"under a rupee earns nothing on spend", 99, false, PointsAward{Base: 10, Total: 10}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := rules.Award(c.priceMinor, c.onTime); got != c.want {
				t.Fatalf("Award = %+v, want %+v", got, c.want)
			}
		})
	}

	off := rules
	off.Enabled = false
	if got := off.Award(34000, true); got != (PointsAward{}) {
		t.Errorf("a pharmacy with no scheme awards nothing, got %+v", got)
	}
}

func TestLoyaltyValidate(t *testing.T) {
	cases := []struct {
		name    string
		in      LoyaltyRules
		wantErr bool
	}{
		{"the defaults", DefaultLoyalty(), false},
		{"all nought", LoyaltyRules{Enabled: true}, false},
		{"a negative flat award", LoyaltyRules{PointsPerFill: -1}, true},
		{"a negative on-time bonus", LoyaltyRules{OnTimeBonus: -5}, true},
		{"an absurd rate", LoyaltyRules{PointsPerUnit: MaxPointsRule + 1}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.in.Validate()
			if c.wantErr && err == nil {
				t.Fatal("wanted an error")
			}
			if !c.wantErr && err != nil {
				t.Fatalf("returned %v", err)
			}
		})
	}
}

// TestStatementRunsABalance checks the running total and that it is built from
// the same rows the run-out dates are, so the two can never disagree.
func TestStatementRunsABalance(t *testing.T) {
	daily := Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1}}}
	item := Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: UnitTablet}

	rows := Coverage([]Fill{
		{ID: "f1", Item: item, Regimen: daily, DispensedOn: MustParseDate("2026-01-01"),
			QuantityMilli: 30000, PriceMinor: 12000},
		{ID: "f2", Item: item, Regimen: daily, DispensedOn: MustParseDate("2026-01-28"),
			QuantityMilli: 30000, PriceMinor: 12000},
	})

	ledger, balance := Statement(rows, DefaultLoyalty())
	if len(ledger) != 2 {
		t.Fatalf("got %d ledger rows, want 2", len(ledger))
	}
	// First fill: 10 flat + 120 spend, nothing to be on time for.
	if ledger[0].Award.Total != 130 || ledger[0].Balance != 130 {
		t.Errorf("row 1 = %+v, balance %d, want 130/130", ledger[0].Award, ledger[0].Balance)
	}
	// Second fill: collected before running out, so the bonus applies.
	if !ledger[1].OnTime {
		t.Error("the second fill was collected early and is on time")
	}
	if ledger[1].Award.Total != 150 || ledger[1].Balance != 280 {
		t.Errorf("row 2 = %+v, balance %d, want 150/280", ledger[1].Award, ledger[1].Balance)
	}
	if balance != 280 {
		t.Errorf("balance = %d, want 280", balance)
	}
}

// TestStatementOrdersByDispensingDate: a patient reads their statement as a
// history, whatever order the fills were typed in.
func TestStatementOrdersByDispensingDate(t *testing.T) {
	item := Item{Molecule: "Metformin", Strength: "500 mg", Unit: UnitTablet}
	rows := []Covered{
		{FillID: "f2", Item: item, DispensedOn: MustParseDate("2026-02-01"), PriceMinor: 200},
		{FillID: "f1", Item: item, DispensedOn: MustParseDate("2026-01-01"), PriceMinor: 100},
	}
	ledger, _ := Statement(rows, DefaultLoyalty())
	if ledger[0].FillID != "f1" || ledger[1].FillID != "f2" {
		t.Errorf("order = %s, %s; want oldest first", ledger[0].FillID, ledger[1].FillID)
	}
}
