package refill

import (
	"testing"
)

// qty is a readable quantity in a test: qty("1.5") is one and a half units.
func qty(t *testing.T, raw string) int {
	t.Helper()
	milli, err := ParseQuantity(raw)
	if err != nil {
		t.Fatalf("ParseQuantity(%q) returned %v", raw, err)
	}
	return milli
}

// TestDaysOfSupply is the whole of the core computation, one case at a time.
//
// Every row here is a thing that happens at a pharmacy counter. The ones that
// matter most are the ones where the honest answer is "unknown": a wrongly
// confident run-out date is the defect this tool exists to not have, and it is
// checked here that an unknown answer carries no date at all rather than a
// plausible one.
func TestDaysOfSupply(t *testing.T) {
	cases := []struct {
		name string
		// what was dispensed and how it is to be taken
		regimen  Regimen
		quantity string
		startOn  string

		wantKnown     bool
		wantDays      int
		wantCovers    string // "" means no whole day is covered
		wantRunsOut   string
		wantRemainder string
		wantPartial   bool
	}{
		// ---------- the ordinary case ----------
		{
			name:        "one tablet once a day, a month's supply",
			regimen:     Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1}}},
			quantity:    "30",
			startOn:     "2026-01-01",
			wantKnown:   true,
			wantDays:    30,
			wantCovers:  "2026-01-30",
			wantRunsOut: "2026-01-31",
		},

		// ---------- fractional tablets ----------
		{
			name:        "half a tablet twice a day is one tablet a day",
			regimen:     Regimen{Steps: []RegimenStep{{DoseMilli: 500, TimesPerDay: 2}}},
			quantity:    "30",
			startOn:     "2026-01-01",
			wantKnown:   true,
			wantDays:    30,
			wantCovers:  "2026-01-30",
			wantRunsOut: "2026-01-31",
		},
		{
			name:        "half a tablet once a day doubles the supply",
			regimen:     Regimen{Steps: []RegimenStep{{DoseMilli: 500, TimesPerDay: 1}}},
			quantity:    "30",
			startOn:     "2026-01-01",
			wantKnown:   true,
			wantDays:    60,
			wantCovers:  "2026-03-01",
			wantRunsOut: "2026-03-02",
		},
		{
			name:        "a quarter tablet once a day",
			regimen:     Regimen{Steps: []RegimenStep{{DoseMilli: 250, TimesPerDay: 1}}},
			quantity:    "10",
			startOn:     "2026-01-01",
			wantKnown:   true,
			wantDays:    40,
			wantCovers:  "2026-02-09",
			wantRunsOut: "2026-02-10",
		},
		{
			name:        "one and a half tablets once a day leaves half a tablet over",
			regimen:     Regimen{Steps: []RegimenStep{{DoseMilli: 1500, TimesPerDay: 1}}},
			quantity:    "10",
			startOn:     "2026-01-01",
			wantKnown:   true,
			wantDays:    6,
			wantCovers:  "2026-01-06",
			wantRunsOut: "2026-01-07",
			// Six days take nine tablets. The tenth is half a day's dose: a
			// part day, not a seventh day, and not nothing either.
			wantRemainder: "1",
			wantPartial:   true,
		},

		// ---------- a run-out date landing on a day boundary ----------
		{
			name:        "an exact division runs out with nothing left over",
			regimen:     Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 2}}},
			quantity:    "28",
			startOn:     "2026-01-01",
			wantKnown:   true,
			wantDays:    14,
			wantCovers:  "2026-01-14",
			wantRunsOut: "2026-01-15",
		},
		{
			name:        "a remainder short of a full day is a part day, not another day",
			regimen:     Regimen{Steps: []RegimenStep{{DoseMilli: 2000, TimesPerDay: 2}}},
			quantity:    "30",
			startOn:     "2026-01-01",
			wantKnown:   true,
			wantDays:    7,
			wantCovers:  "2026-01-07",
			wantRunsOut: "2026-01-08",
			// Seven days take 28 tablets; two are left, which is half of the
			// eighth day's four.
			wantRemainder: "2",
			wantPartial:   true,
		},
		{
			name:        "not even one whole day's dose covers no day at all",
			regimen:     Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 2}}},
			quantity:    "1",
			startOn:     "2026-01-01",
			wantKnown:   true,
			wantDays:    0,
			wantCovers:  "", // no day is fully covered
			wantRunsOut: "2026-01-01",
			// The patient does not have a full day's dose even today, and the
			// run-out date is today. Saying "one day" here would promise a day
			// of cover that is not in the packet.
			wantRemainder: "1",
			wantPartial:   true,
		},
		{
			name:      "a supply that crosses a leap day",
			regimen:   Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1}}},
			quantity:  "30",
			startOn:   "2028-02-01",
			wantKnown: true,
			wantDays:  30,
			// February 2028 has 29 days, so the thirtieth day is 1 March.
			wantCovers:  "2028-03-01",
			wantRunsOut: "2028-03-02",
		},
		{
			name:        "the same supply in a common year runs a day further into March",
			regimen:     Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1}}},
			quantity:    "30",
			startOn:     "2027-02-01",
			wantKnown:   true,
			wantDays:    30,
			wantCovers:  "2027-03-02",
			wantRunsOut: "2027-03-03",
		},
		{
			name:        "a supply that crosses the new year",
			regimen:     Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1}}},
			quantity:    "30",
			startOn:     "2026-12-20",
			wantKnown:   true,
			wantDays:    30,
			wantCovers:  "2027-01-18",
			wantRunsOut: "2027-01-19",
		},

		// ---------- a dose change part-way through the supply ----------
		{
			name: "two a day for a week then one a day, the quantity reaching the second step",
			regimen: Regimen{Steps: []RegimenStep{
				{DoseMilli: 1000, TimesPerDay: 2, Days: 7},
				{DoseMilli: 1000, TimesPerDay: 1},
			}},
			quantity:    "30",
			startOn:     "2026-01-01",
			wantKnown:   true,
			wantDays:    23, // 7 days at two, then 16 days at one
			wantCovers:  "2026-01-23",
			wantRunsOut: "2026-01-24",
		},
		{
			name: "a dose change the quantity never reaches",
			regimen: Regimen{Steps: []RegimenStep{
				{DoseMilli: 1000, TimesPerDay: 2, Days: 30},
				{DoseMilli: 1000, TimesPerDay: 1},
			}},
			quantity:    "10",
			startOn:     "2026-01-01",
			wantKnown:   true,
			wantDays:    5,
			wantCovers:  "2026-01-05",
			wantRunsOut: "2026-01-06",
		},
		{
			name: "a dose change the quantity never reaches, with a remainder",
			regimen: Regimen{Steps: []RegimenStep{
				{DoseMilli: 1000, TimesPerDay: 3, Days: 10},
				{DoseMilli: 1000, TimesPerDay: 1},
			}},
			quantity:      "8",
			startOn:       "2026-01-01",
			wantKnown:     true,
			wantDays:      2,
			wantCovers:    "2026-01-02",
			wantRunsOut:   "2026-01-03",
			wantRemainder: "2",
			wantPartial:   true,
		},
		{
			name: "a taper: one and a half for ten days, then half, half twice a day",
			regimen: Regimen{Steps: []RegimenStep{
				{DoseMilli: 1500, TimesPerDay: 1, Days: 10},
				{DoseMilli: 500, TimesPerDay: 2},
			}},
			quantity:    "30",
			startOn:     "2026-01-01",
			wantKnown:   true,
			wantDays:    25, // 15 tablets in ten days, then 15 days at one
			wantCovers:  "2026-01-25",
			wantRunsOut: "2026-01-26",
		},
		{
			name: "the dose change lands exactly on the last tablet",
			regimen: Regimen{Steps: []RegimenStep{
				{DoseMilli: 1000, TimesPerDay: 2, Days: 5},
				{DoseMilli: 1000, TimesPerDay: 1},
			}},
			quantity:    "10",
			startOn:     "2026-01-01",
			wantKnown:   true,
			wantDays:    5,
			wantCovers:  "2026-01-05",
			wantRunsOut: "2026-01-06",
		},

		// ---------- a liquid ----------
		{
			name:          "a syrup at five millilitres three times a day",
			regimen:       Regimen{Steps: []RegimenStep{{DoseMilli: 5000, TimesPerDay: 3}}},
			quantity:      "100",
			startOn:       "2026-01-01",
			wantKnown:     true,
			wantDays:      6,
			wantCovers:    "2026-01-06",
			wantRunsOut:   "2026-01-07",
			wantRemainder: "10",
			wantPartial:   true,
		},

		// ---------- the cases with no answer ----------
		{
			name:      "an as-needed item has no run-out date and is never given one",
			regimen:   Regimen{AsNeeded: true, Note: "one when the pain is bad, up to three a day"},
			quantity:  "30",
			startOn:   "2026-01-01",
			wantKnown: false,
		},
		{
			name:      "no quantity recorded",
			regimen:   Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1}}},
			quantity:  "0",
			startOn:   "2026-01-01",
			wantKnown: false,
		},
		{
			name:      "no start date recorded",
			regimen:   Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1}}},
			quantity:  "30",
			startOn:   "",
			wantKnown: false,
		},
		{
			name:      "a regimen with no steps at all",
			regimen:   Regimen{},
			quantity:  "30",
			startOn:   "2026-01-01",
			wantKnown: false,
		},
		{
			name:      "a regimen with no dose",
			regimen:   Regimen{Steps: []RegimenStep{{DoseMilli: 0, TimesPerDay: 1}}},
			quantity:  "30",
			startOn:   "2026-01-01",
			wantKnown: false,
		},
		{
			name:      "a regimen with no frequency",
			regimen:   Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 0}}},
			quantity:  "30",
			startOn:   "2026-01-01",
			wantKnown: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var start Date
			if c.startOn != "" {
				start = MustParseDate(c.startOn)
			}
			got := DaysOfSupply(c.regimen, qty(t, c.quantity), start)

			if got.Known != c.wantKnown {
				t.Fatalf("known = %v (%s), want %v", got.Known, got.Reason, c.wantKnown)
			}
			if !c.wantKnown {
				// An unknown answer must carry no date and no day count at
				// all. A caller that forgets to check Known must not be able
				// to print something that looks like an answer.
				if got.RunsOutOn != (Date{}) {
					t.Errorf("an unknown supply carries a run-out date of %s; it must carry none", got.RunsOutOn)
				}
				if got.CoversThrough != (Date{}) {
					t.Errorf("an unknown supply covers through %s; it must carry no date", got.CoversThrough)
				}
				if got.Days != 0 {
					t.Errorf("an unknown supply reports %d days; it must report none", got.Days)
				}
				if got.Reason == "" {
					t.Error("an unknown supply must say why, in words the pharmacist can act on")
				}
				return
			}

			if got.Days != c.wantDays {
				t.Errorf("days = %d, want %d", got.Days, c.wantDays)
			}
			if got.CoversThrough.String() != c.wantCovers {
				t.Errorf("coversThrough = %q, want %q", got.CoversThrough, c.wantCovers)
			}
			if got.RunsOutOn.String() != c.wantRunsOut {
				t.Errorf("runsOutOn = %q, want %q", got.RunsOutOn, c.wantRunsOut)
			}
			wantRemainder := 0
			if c.wantRemainder != "" {
				wantRemainder = qty(t, c.wantRemainder)
			}
			if got.RemainderMilli != wantRemainder {
				t.Errorf("remainder = %s, want %s",
					FormatQuantity(got.RemainderMilli), FormatQuantity(wantRemainder))
			}
			if got.PartialFinalDay != c.wantPartial {
				t.Errorf("partialFinalDay = %v, want %v", got.PartialFinalDay, c.wantPartial)
			}
			// The run-out day is always the day after the last covered day,
			// and when nothing is covered it is the start day itself. This
			// invariant is what every reminder in the tool is built on.
			if got.Days > 0 {
				if DaysBetween(got.CoversThrough, got.RunsOutOn) != 1 {
					t.Errorf("runs out %s but covers through %s: the run-out day must be the day after the last covered day",
						got.RunsOutOn, got.CoversThrough)
				}
				if DaysBetween(got.StartOn, got.RunsOutOn) != got.Days {
					t.Errorf("%d days from %s should run out on the day %d days later, not %s",
						got.Days, got.StartOn, got.Days, got.RunsOutOn)
				}
			} else if !got.RunsOutOn.Equal(got.StartOn) {
				t.Errorf("with no whole day covered the run-out day is the start day, not %s", got.RunsOutOn)
			}
		})
	}
}

// TestDaysOfSupplyDoesNotRoundUp walks a whole day's worth of quantities one
// dose at a time. Between one run-out date and the next there must be no
// quantity that reports the later date, because that is the shape of an
// off-by-one that only shows up on a Tuesday.
func TestDaysOfSupplyDoesNotRoundUp(t *testing.T) {
	regimen := Regimen{Steps: []RegimenStep{{DoseMilli: 500, TimesPerDay: 3}}} // 1.5 a day
	start := MustParseDate("2026-06-01")

	for tablets := 0; tablets <= 20; tablets++ {
		milli := tablets * MilliPerUnit
		got := DaysOfSupply(regimen, milli, start)
		wantDays := milli / 1500
		if tablets == 0 {
			if got.Known {
				t.Fatal("no quantity at all must be unknown, not nought days")
			}
			continue
		}
		if !got.Known {
			t.Fatalf("%d tablets: %s", tablets, got.Reason)
		}
		if got.Days != wantDays {
			t.Errorf("%d tablets at 1.5 a day = %d days, want %d", tablets, got.Days, wantDays)
		}
		if got.RunsOutOn != AddDays(start, wantDays) {
			t.Errorf("%d tablets: runs out %s, want %s", tablets, got.RunsOutOn, AddDays(start, wantDays))
		}
	}
}

// TestDaysOfSupplyLegsShowTheWorking checks the per-step trace, because the
// interface shows it as the explanation of a date and an explanation that does
// not match the date is worse than none.
func TestDaysOfSupplyLegsShowTheWorking(t *testing.T) {
	got := DaysOfSupply(Regimen{Steps: []RegimenStep{
		{DoseMilli: 1000, TimesPerDay: 2, Days: 7},
		{DoseMilli: 1000, TimesPerDay: 1},
	}}, qty(t, "30"), MustParseDate("2026-01-01"))

	if len(got.Legs) != 2 {
		t.Fatalf("got %d legs, want one per step the supply reached", len(got.Legs))
	}
	if got.Legs[0].Days != 7 || got.Legs[0].DailyMilli != 2000 {
		t.Errorf("leg 1 = %d days at %d, want 7 days at 2000", got.Legs[0].Days, got.Legs[0].DailyMilli)
	}
	if got.Legs[0].From.String() != "2026-01-01" || got.Legs[0].To.String() != "2026-01-07" {
		t.Errorf("leg 1 runs %s..%s, want 2026-01-01..2026-01-07", got.Legs[0].From, got.Legs[0].To)
	}
	if got.Legs[1].From.String() != "2026-01-08" || got.Legs[1].To.String() != "2026-01-23" {
		t.Errorf("leg 2 runs %s..%s, want 2026-01-08..2026-01-23", got.Legs[1].From, got.Legs[1].To)
	}

	total := 0
	for _, leg := range got.Legs {
		total += leg.Days
	}
	if total != got.Days {
		t.Errorf("the legs add up to %d days but the supply says %d", total, got.Days)
	}
}

// TestCoverageStacksAnEarlyRefill is the behaviour that keeps a pharmacy's best
// patients off the wrong list. Somebody who collects a week early still has a
// week in hand, so the new supply starts when the old one ends.
func TestCoverageStacksAnEarlyRefill(t *testing.T) {
	daily := Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1}}}
	item := Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: UnitTablet}

	rows := Coverage([]Fill{
		{ID: "f1", Item: item, Regimen: daily, DispensedOn: MustParseDate("2026-01-01"), QuantityMilli: qty(t, "30")},
		{ID: "f2", Item: item, Regimen: daily, DispensedOn: MustParseDate("2026-01-24"), QuantityMilli: qty(t, "30")},
	})

	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	if rows[0].Supply.RunsOutOn.String() != "2026-01-31" {
		t.Fatalf("the first supply runs out %s, want 2026-01-31", rows[0].Supply.RunsOutOn)
	}
	if !rows[1].Stacked {
		t.Error("a fill collected while the last one is still in hand must be stacked behind it")
	}
	if rows[1].Supply.StartOn.String() != "2026-01-31" {
		t.Errorf("the second supply starts %s, want 2026-01-31 — the day the first runs out", rows[1].Supply.StartOn)
	}
	if rows[1].Supply.RunsOutOn.String() != "2026-03-02" {
		t.Errorf("the second supply runs out %s, want 2026-03-02", rows[1].Supply.RunsOutOn)
	}
	if rows[1].GapDays != 0 {
		t.Errorf("gapDays = %d, want 0: the patient was never without", rows[1].GapDays)
	}
	if !rows[1].OnTime {
		t.Error("collecting before running out is on time")
	}
}

// TestCoverageReportsAGap is the other half: a patient who came back late was
// without their medicine for those days, and the pharmacy should see it.
func TestCoverageReportsAGap(t *testing.T) {
	daily := Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1}}}
	item := Item{Molecule: "Metformin", Strength: "500 mg", Unit: UnitTablet}

	rows := Coverage([]Fill{
		{ID: "f1", Item: item, Regimen: daily, DispensedOn: MustParseDate("2026-01-01"), QuantityMilli: qty(t, "30")},
		{ID: "f2", Item: item, Regimen: daily, DispensedOn: MustParseDate("2026-02-05"), QuantityMilli: qty(t, "30")},
	})

	if rows[1].Stacked {
		t.Error("a fill collected after the last one ran out is not stacked")
	}
	if rows[1].GapDays != 5 {
		t.Errorf("gapDays = %d, want 5 — ran out on the 31st, came back on the 5th", rows[1].GapDays)
	}
	if rows[1].OnTime {
		t.Error("coming back five days after running out is not on time")
	}
	if rows[1].Supply.StartOn.String() != "2026-02-05" {
		t.Errorf("the second supply starts %s, want the day it was collected", rows[1].Supply.StartOn)
	}
}

// TestCoverageHonoursAnExplicitStartDate: the pharmacist asked the patient how
// many they had at home. They know; the tool does not.
func TestCoverageHonoursAnExplicitStartDate(t *testing.T) {
	daily := Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1}}}
	item := Item{Molecule: "Losartan", Strength: "50 mg", Unit: UnitTablet}

	rows := Coverage([]Fill{{
		ID: "f1", Item: item, Regimen: daily,
		DispensedOn:   MustParseDate("2026-01-01"),
		StartOn:       MustParseDate("2026-01-11"),
		QuantityMilli: qty(t, "30"),
	}})

	if rows[0].Supply.StartOn.String() != "2026-01-11" {
		t.Errorf("start = %s, want the date the pharmacist recorded", rows[0].Supply.StartOn)
	}
	if rows[0].Supply.RunsOutOn.String() != "2026-02-10" {
		t.Errorf("runs out %s, want 2026-02-10", rows[0].Supply.RunsOutOn)
	}
}

// TestCoverageAnUnknownFillDoesNotMoveTheChain: a fill nobody can count must
// not silently extend or shorten the next one.
func TestCoverageAnUnknownFillDoesNotMoveTheChain(t *testing.T) {
	daily := Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1}}}
	item := Item{Molecule: "Salbutamol", Strength: "100 mcg", Unit: UnitDose}

	rows := Coverage([]Fill{
		{ID: "f1", Item: item, Regimen: Regimen{AsNeeded: true}, DispensedOn: MustParseDate("2026-01-01"), QuantityMilli: qty(t, "200")},
		{ID: "f2", Item: item, Regimen: daily, DispensedOn: MustParseDate("2026-02-01"), QuantityMilli: qty(t, "30")},
	})

	if rows[0].Supply.Known {
		t.Fatal("an as-needed fill must not produce a supply")
	}
	if rows[1].Supply.StartOn.String() != "2026-02-01" {
		t.Errorf("the next fill starts %s, want the day it was dispensed", rows[1].Supply.StartOn)
	}
	if rows[1].OnTime {
		t.Error("there is no earlier run-out date to have been on time for")
	}

	latest, found := Latest(rows)
	if !found || latest.FillID != "f2" {
		t.Fatalf("Latest = %v/%v, want the last countable fill f2", latest.FillID, found)
	}
}

// TestLatestWithNothingCountable: a patient whose only fill is PRN has no
// run-out date anywhere, and Latest must say so rather than return a zero row
// that reads like one.
func TestLatestWithNothingCountable(t *testing.T) {
	rows := Coverage([]Fill{{
		ID:            "f1",
		Item:          Item{Molecule: "Paracetamol", Strength: "500 mg", Unit: UnitTablet},
		Regimen:       Regimen{AsNeeded: true},
		DispensedOn:   MustParseDate("2026-01-01"),
		QuantityMilli: 15000,
	}})
	if _, found := Latest(rows); found {
		t.Error("Latest must report false when no fill of the item can be counted")
	}
}
