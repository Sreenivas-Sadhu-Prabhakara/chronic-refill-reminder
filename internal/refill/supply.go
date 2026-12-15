package refill

import (
	"fmt"
	"sort"
)

// Leg is one stretch of calendar at one daily dose, kept so the interface can
// show how a run-out date was arrived at rather than only asserting it.
type Leg struct {
	DailyMilli int  `json:"dailyMilli"`
	Days       int  `json:"days"`
	From       Date `json:"from"`
	To         Date `json:"to"`
}

// Supply is how long one quantity of one item lasts, and when it stops.
//
// Known is the field that matters. When it is false there is no run-out date,
// no days of supply and nothing to count down to, and every one of those fields
// is left at its zero value so that a caller which forgets to check cannot
// print a confident date that was never computed. A reminder built on a guessed
// date is worse than no reminder: it tells a patient their medicine runs out on
// a day it does not.
type Supply struct {
	Known bool `json:"known"`
	// Reason says why there is no answer, in words the pharmacist can read.
	Reason string `json:"reason,omitempty"`

	// StartOn is the first day this quantity is being taken from.
	StartOn Date `json:"startOn"`
	// Days is the number of whole days the quantity covers from StartOn.
	Days int `json:"days"`
	// CoversThrough is the last day on which a full day's dose is in hand. It
	// is the zero date when the quantity does not cover even one whole day.
	CoversThrough Date `json:"coversThrough"`
	// RunsOutOn is the first day on which a full day's dose is not in hand.
	// This is the date the whole tool turns on.
	RunsOutOn Date `json:"runsOutOn"`
	// RemainderMilli is what is left over after the whole days: a part day's
	// worth, not enough for a full day.
	RemainderMilli int `json:"remainderMilli"`
	// PartialFinalDay is true when there is a remainder, so the interface can
	// say "covers to the 14th, with a part day over" rather than implying the
	// last day is a whole one.
	PartialFinalDay bool `json:"partialFinalDay"`
	// Legs is the working: each stretch at each daily dose.
	Legs []Leg `json:"legs"`
}

// unknownSupply is the only way a Supply with Known false is built, so the
// fields that have no answer are guaranteed to be at their zero values.
func unknownSupply(reason string) Supply {
	return Supply{Known: false, Reason: reason, Legs: []Leg{}}
}

// DaysOfSupply is the core computation of this tool: how long quantityMilli of
// an item lasts against the regimen it was dispensed against, starting on
// startOn.
//
// Quantity and dose are both in thousandths of a unit, so a half tablet twice a
// day is 500 × 2 = 1000 a day and thirty tablets is 30,000 — an exact integer
// division, with no float anywhere near a date.
//
// A day is covered only if a full day's dose is in hand for it. Thirty tablets
// at four a day cover seven whole days and leave two tablets, which is a part
// of an eighth day: the quantity covers through day seven and runs out on day
// eight, with the remainder reported rather than rounded away in either
// direction. Rounding up would promise a day of cover that is not there;
// rounding the remainder out of existence would lose the tablets the patient
// can see in the strip.
//
// It returns Known false — and no date at all — for an as-needed item, a
// regimen the register would not accept, a missing start date and a missing
// quantity. Those are the four ways a run-out date can be unknowable at the
// counter, and in each of them a guess would be a confident lie.
func DaysOfSupply(r Regimen, quantityMilli int, startOn Date) Supply {
	if r.AsNeeded {
		return unknownSupply("taken as needed, so how long it lasts depends on how often the patient needs it — this tool will not guess a run-out date")
	}
	if err := r.Validate(); err != nil {
		return unknownSupply("the regimen is incomplete: " + err.Error())
	}
	if startOn.Zero() {
		return unknownSupply("no start date recorded, so there is no day to count from")
	}
	if quantityMilli <= 0 {
		return unknownSupply("no quantity recorded, so there is nothing to count")
	}
	if quantityMilli > MaxQuantityMilli {
		return unknownSupply("the quantity is larger than this tool will compute")
	}

	out := Supply{Known: true, StartOn: startOn, Legs: []Leg{}}
	remaining := quantityMilli
	cursor := startOn

	for index, step := range r.Steps {
		daily := step.DailyMilli()
		last := index == len(r.Steps)-1

		// A bounded step the quantity gets all the way through.
		if !last && remaining >= daily*step.Days {
			remaining -= daily * step.Days
			out.Legs = append(out.Legs, Leg{
				DailyMilli: daily,
				Days:       step.Days,
				From:       cursor,
				To:         AddDays(cursor, step.Days-1),
			})
			out.Days += step.Days
			cursor = AddDays(cursor, step.Days)
			continue
		}

		// Otherwise the quantity runs out inside this step. Integer division:
		// whole days first, and whatever will not make a whole day is the
		// remainder.
		whole := remaining / daily
		remaining -= whole * daily
		if whole > 0 {
			out.Legs = append(out.Legs, Leg{
				DailyMilli: daily,
				Days:       whole,
				From:       cursor,
				To:         AddDays(cursor, whole-1),
			})
			out.Days += whole
			cursor = AddDays(cursor, whole)
		}
		break
	}

	out.RemainderMilli = remaining
	out.PartialFinalDay = remaining > 0
	out.RunsOutOn = cursor
	if out.Days > 0 {
		out.CoversThrough = AddDays(cursor, -1)
	}
	return out
}

// Covered is one fill placed on the calendar, with the supply it produces and
// what happened either side of it.
type Covered struct {
	FillID string `json:"fillId"`
	Item   Item   `json:"item"`
	// DispensedOn is the day it was handed over, which is not always the day
	// the patient starts taking from it.
	DispensedOn Date `json:"dispensedOn"`
	// PriceMinor is what the patient paid for this fill, in integer minor
	// units — paise or centavos. It is carried here so the loyalty statement
	// reads from the same rows as the run-out dates.
	PriceMinor int64  `json:"priceMinor"`
	Supply     Supply `json:"supply"`
	// Stacked is true when the fill was collected while the previous supply
	// was still in hand, so it starts the day after that one runs out rather
	// than on the day it was collected. A patient who refills a week early is
	// the pharmacy's best patient, and a tool that reset the clock to the
	// collection date would start reminding them a week too soon, every time,
	// for ever.
	Stacked bool `json:"stacked"`
	// GapDays is how many days the patient had nothing in hand before this
	// fill began — the number that says a chronic patient actually went
	// without, which is the churn this tool exists to see coming.
	GapDays int `json:"gapDays"`
	// OnTime is true when this fill continues an earlier one that was still in
	// hand, or had run out that very day. It is false for the first fill of an
	// item, and for one that follows a fill whose supply could not be
	// computed, because in neither case is there a day to have been on time
	// for. It is what the loyalty on-time bonus is paid against.
	OnTime bool `json:"onTime"`
}

// Coverage lays a patient's fills of ONE item out on the calendar in order.
//
// Fills are placed end to end: a fill collected while the last one is still in
// hand starts the day the last one runs out, not the day it was collected,
// unless the pharmacist recorded a start date of their own, which always wins
// because they are the one who asked the patient how many were left at home.
//
// Every fill passed in must share one Item.Key. Fills of different strengths of
// the same molecule are different supplies and must be laid out separately; the
// register does that before it calls this.
func Coverage(fills []Fill) []Covered {
	ordered := make([]Fill, len(fills))
	copy(ordered, fills)
	sort.SliceStable(ordered, func(a, b int) bool {
		if ordered[a].DispensedOn != ordered[b].DispensedOn {
			return ordered[a].DispensedOn.Before(ordered[b].DispensedOn)
		}
		return ordered[a].ID < ordered[b].ID
	})

	out := make([]Covered, 0, len(ordered))
	var cursor Date // the first day not yet covered by anything

	for _, fill := range ordered {
		start := fill.StartOn
		if start.Zero() {
			start = MaxDate(fill.DispensedOn, cursor)
		}
		row := Covered{
			FillID:      fill.ID,
			Item:        fill.Item,
			DispensedOn: fill.DispensedOn,
			PriceMinor:  fill.PriceMinor,
			Supply:      DaysOfSupply(fill.Regimen, fill.QuantityMilli, start),
		}
		row.Stacked = !fill.DispensedOn.Zero() && start.After(fill.DispensedOn)
		if !cursor.Zero() {
			if start.After(cursor) {
				row.GapDays = DaysBetween(cursor, start)
			} else {
				row.OnTime = true
			}
		}
		out = append(out, row)

		// A fill whose supply cannot be computed ends nowhere, so it cannot
		// move the cursor. The next fill starts from its own day instead of
		// from a date nobody knows.
		if row.Supply.Known {
			cursor = row.Supply.RunsOutOn
		}
	}
	return out
}

// Latest is the last fill in a coverage run whose supply is known — the one
// that holds the run-out date a reminder is built on. It reports false when
// every fill of the item is unknown.
func Latest(rows []Covered) (Covered, bool) {
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].Supply.Known {
			return rows[i], true
		}
	}
	return Covered{}, false
}

// DescribeSupply renders a known supply as a sentence for the pharmacist's
// screen: the working behind the date, not the date on its own.
func DescribeSupply(s Supply, unit Unit) string {
	if !s.Known {
		return "days of supply unknown — " + s.Reason
	}
	out := fmt.Sprintf("%d days from %s, covering through %s, runs out %s",
		s.Days, s.StartOn, s.CoversThrough, s.RunsOutOn)
	if s.Days == 0 {
		out = fmt.Sprintf("not even one whole day from %s: runs out %s", s.StartOn, s.RunsOutOn)
	}
	if s.PartialFinalDay {
		out += fmt.Sprintf(" (%s %s left over, less than one day's dose)",
			FormatQuantity(s.RemainderMilli), unit.Plural(s.RemainderMilli/MilliPerUnit))
	}
	return out
}
