// Package refill is the whole of the chronic refill reminder's reasoning: how
// long a quantity of medicine lasts against the regimen it was dispensed
// against, when the patient runs out, which reminders a pharmacist should be
// preparing today, and how many loyalty points a fill is worth.
//
// Nothing in this package talks to a network, writes a log line, or knows what
// a patient is called beyond carrying the string the pharmacist typed.
package refill

// The figures below are this tool's starting points. Every one of them is
// editable in the interface, and the arithmetic follows the pharmacy's figure
// once it has been set. None of them is a rule from any authority — a refill
// reminder is a commercial courtesy, not a statutory obligation, and no
// regulator publishes a lead time for one.
const (
	// DefaultLeadDays is how many days before the run-out date a reminder
	// becomes due for the pharmacist to prepare. A week is enough time for a
	// patient to come in, and close enough that the message is not forgotten.
	DefaultLeadDays = 7

	// DefaultHorizonDays is how much further ahead the worklist looks, so a
	// fortnight's calls can be planned on a quiet afternoon rather than only
	// the ones that are due today.
	DefaultHorizonDays = 14

	// DefaultOverdueGraceDays is how long a run-out date stays on the worklist
	// after it has passed. Beyond this the patient has most likely gone
	// elsewhere or stopped, and a message a month late is not a courtesy.
	DefaultOverdueGraceDays = 30

	// MaxLeadDays bounds the three settings above, so a mistyped figure cannot
	// put every patient on today's list or empty the list entirely.
	MaxLeadDays = 365
)

// Loyalty defaults. Points are whole numbers and nothing in this tool ever
// divides them, so a balance is exact however many fills it is made of.
const (
	// DefaultPointsPerUnit is points awarded per whole major currency unit of
	// the fill — one point per rupee or peso spent. Integer division, so the
	// paise and centavos of a fill round down and never accumulate a fraction.
	DefaultPointsPerUnit = 1

	// DefaultPointsPerFill is a flat award for turning up at all, regardless
	// of what the fill cost.
	DefaultPointsPerFill = 10

	// DefaultOnTimeBonus is added when a repeat fill is collected on or before
	// the day the previous supply ran out — the behaviour the pharmacy is
	// actually trying to encourage.
	DefaultOnTimeBonus = 20

	// MaxPointsRule bounds each of the three above.
	MaxPointsRule = 100000
)

// Limits on what the register will accept. They exist so that arithmetic on a
// mistyped figure cannot overflow or produce a run-out date in the year 9999.
const (
	// MilliPerUnit is the fixed scale for every quantity and dose in this
	// tool: one thousandth of a tablet, capsule, millilitre or metered dose.
	// Halves, quarters, eighths and tenths are all exact at this scale, which
	// covers every fraction a tablet is actually broken into.
	//
	// shortcut: a one-third tablet is not exactly representable (333 of 1000),
	// and ParseQuantity rounds it. Upgrade to an exact rational if a regimen
	// in thirds ever turns up in practice; splitting a tablet in three is not
	// something a scored tablet supports, so it has not.
	MilliPerUnit = 1000

	// MaxQuantityMilli is the largest quantity one fill may record: 100,000
	// units. A pharmacy dispensing more than that in one go is not the user of
	// this tool.
	MaxQuantityMilli = 100000 * MilliPerUnit

	// MaxDoseMilli is the largest single intake: 100 units.
	MaxDoseMilli = 100 * MilliPerUnit

	// MaxTimesPerDay bounds the number of intakes a day.
	MaxTimesPerDay = 24

	// MaxStepDays bounds a bounded regimen step, and with it the longest
	// supply the tool will compute.
	MaxStepDays = 3650

	// MaxRegimenSteps bounds a regimen. Two or three is normal: a loading
	// period and then the maintenance dose.
	MaxRegimenSteps = 8

	// MaxTextRunes bounds every free-text field the pharmacist types, so the
	// data file cannot be grown without limit through the interface.
	MaxTextRunes = 400

	// MaxAmountMinor bounds a fill price at ten million major units in minor
	// units.
	MaxAmountMinor = 10_000_000 * 100
)
