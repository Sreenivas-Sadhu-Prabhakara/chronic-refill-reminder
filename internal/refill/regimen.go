package refill

import (
	"errors"
	"fmt"
	"strings"
)

// Item is one dispensable thing: a molecule at a strength in a form.
//
// The strength is part of the identity and not a detail. Amlodipine 5 mg and
// amlodipine 10 mg are two different supplies that run out on two different
// days, and a tool that added forty of one to thirty of the other and divided
// by a daily dose would produce a confident, wrong date. The brand is recorded
// because it is what is on the box the patient was handed, but it is not part
// of the identity: the same molecule at the same strength from a different
// manufacturer continues the same supply.
type Item struct {
	Molecule string `json:"molecule"`
	Strength string `json:"strength"`
	Unit     Unit   `json:"unit"`
	Brand    string `json:"brand,omitempty"`
}

// Key identifies the supply this item belongs to. Spaces and case are stripped
// out of the molecule and the strength so that "5 mg", "5mg" and "5 MG" are one
// supply rather than three, which is the difference between one correct run-out
// date and three wrong ones.
func (i Item) Key() string {
	norm := func(s string) string {
		return strings.ToLower(strings.Join(strings.Fields(s), ""))
	}
	return norm(i.Molecule) + "|" + norm(i.Strength) + "|" + string(i.Unit)
}

// Label is the item as the pharmacist reads it on their own screen.
func (i Item) Label() string {
	parts := []string{strings.TrimSpace(i.Molecule)}
	if s := strings.TrimSpace(i.Strength); s != "" {
		parts = append(parts, s)
	}
	out := strings.Join(parts, " ")
	if b := strings.TrimSpace(i.Brand); b != "" {
		out += " (" + b + ")"
	}
	return out
}

// Validate checks an item has the two things a supply cannot be counted
// without: something to call it, and a unit to count it in.
func (i Item) Validate() error {
	if strings.TrimSpace(i.Molecule) == "" {
		return errors.New("the medicine needs a name")
	}
	if err := textLimit("medicine name", i.Molecule); err != nil {
		return err
	}
	if err := textLimit("strength", i.Strength); err != nil {
		return err
	}
	if err := textLimit("brand", i.Brand); err != nil {
		return err
	}
	if _, err := ParseUnit(string(i.Unit)); err != nil {
		return err
	}
	return nil
}

// Normalise trims the text fields and fills in the default unit.
func (i Item) Normalise() Item {
	i.Molecule = strings.Join(strings.Fields(i.Molecule), " ")
	i.Strength = strings.Join(strings.Fields(i.Strength), " ")
	i.Brand = strings.Join(strings.Fields(i.Brand), " ")
	if unit, err := ParseUnit(string(i.Unit)); err == nil {
		i.Unit = unit
	}
	return i
}

// RegimenStep is one period at one dose. Most maintenance medicine is a single
// open-ended step; a step with a number of days in front of an open-ended one
// is how a dose change part-way through a supply is recorded.
type RegimenStep struct {
	// DoseMilli is one intake in thousandths of a unit: 500 is half a tablet.
	DoseMilli int `json:"doseMilli"`
	// TimesPerDay is how many intakes a day.
	TimesPerDay int `json:"timesPerDay"`
	// Days is how long this step lasts. Nought means it runs on until the
	// prescriber changes it, which only the last step may do.
	Days int `json:"days"`
}

// DailyMilli is what one day of this step consumes.
func (s RegimenStep) DailyMilli() int { return s.DoseMilli * s.TimesPerDay }

// Describe renders a step the way a label reads it. It is for the pharmacist's
// screen only. No message this tool prepares for a patient ever contains a
// dose: see message.go.
func (s RegimenStep) Describe(unit Unit) string {
	amount := FormatQuantity(s.DoseMilli)
	if s.DoseMilli == MilliPerUnit/2 {
		amount = "half a"
	}
	frequency := fmt.Sprintf("%d times a day", s.TimesPerDay)
	switch s.TimesPerDay {
	case 1:
		frequency = "once a day"
	case 2:
		frequency = "twice a day"
	}
	// A dose of one unit or less is singular — "half a tablet", "1 tablet" —
	// and anything above it is plural, including a fractional "1.5 tablets".
	count := 2
	if s.DoseMilli <= MilliPerUnit {
		count = 1
	}
	out := fmt.Sprintf("%s %s %s", amount, unit.Plural(count), frequency)
	if s.Days > 0 {
		out += fmt.Sprintf(" for %d days", s.Days)
	}
	return out
}

// Regimen is how the item is to be taken, as the pharmacist read it off the
// prescription.
type Regimen struct {
	// AsNeeded marks a PRN item — taken only when the patient needs it. How
	// long a quantity of it lasts depends on how often that turns out to be,
	// which nobody at the counter knows. Days of supply for a PRN item is not
	// a hard number, and this tool reports it as unknown rather than guessing.
	AsNeeded bool `json:"asNeeded"`
	// Steps is the schedule. Empty for an as-needed item.
	Steps []RegimenStep `json:"steps"`
	// Note is the instruction in the pharmacist's own words — the place a PRN
	// item's maximum dose is recorded, as text the tool never computes on.
	Note string `json:"note,omitempty"`
}

// Validate is the whole of what the register will accept as a regimen.
func (r Regimen) Validate() error {
	if err := textLimit("regimen note", r.Note); err != nil {
		return err
	}
	if r.AsNeeded {
		if len(r.Steps) > 0 {
			return errors.New("an as-needed item has no fixed schedule: put the instruction in the note instead of a dose and frequency")
		}
		return nil
	}
	if len(r.Steps) == 0 {
		return errors.New("a regimen needs at least one step: how much, how often")
	}
	if len(r.Steps) > MaxRegimenSteps {
		return fmt.Errorf("a regimen of %d steps is more than this tool will record (%d)", len(r.Steps), MaxRegimenSteps)
	}
	for index, step := range r.Steps {
		position := fmt.Sprintf("step %d", index+1)
		if step.DoseMilli <= 0 {
			return fmt.Errorf("%s needs a dose", position)
		}
		if step.DoseMilli > MaxDoseMilli {
			return fmt.Errorf("%s has a dose larger than this tool will record", position)
		}
		if step.TimesPerDay <= 0 {
			return fmt.Errorf("%s needs a number of times a day", position)
		}
		if step.TimesPerDay > MaxTimesPerDay {
			return fmt.Errorf("%s is taken more than %d times a day", position, MaxTimesPerDay)
		}
		last := index == len(r.Steps)-1
		switch {
		case last && step.Days != 0:
			return errors.New("the last step of a regimen runs until the prescriber changes it, so leave its number of days blank")
		case !last && step.Days <= 0:
			return fmt.Errorf("%s comes before another step, so it needs a number of days", position)
		case step.Days > MaxStepDays:
			return fmt.Errorf("%s runs for longer than this tool will compute (%d days)", position, MaxStepDays)
		}
	}
	return nil
}

// Describe renders the whole regimen for the pharmacist's screen. Like
// RegimenStep.Describe it never reaches a patient's message.
func (r Regimen) Describe(unit Unit) string {
	if r.AsNeeded {
		if note := strings.TrimSpace(r.Note); note != "" {
			return "as needed — " + note
		}
		return "as needed"
	}
	parts := make([]string, 0, len(r.Steps))
	for _, step := range r.Steps {
		parts = append(parts, step.Describe(unit))
	}
	return strings.Join(parts, ", then ")
}

// Steady is the daily dose of the last, open-ended step: what the patient
// settles on once any change has worked through. It is nought for an as-needed
// item and for an empty regimen.
func (r Regimen) Steady() int {
	if r.AsNeeded || len(r.Steps) == 0 {
		return 0
	}
	return r.Steps[len(r.Steps)-1].DailyMilli()
}

// textLimit bounds a free-text field, counted in runes so that a field in
// Kannada, Tamil or Tagalog gets the same allowance as one in English.
func textLimit(field, value string) error {
	if len([]rune(value)) > MaxTextRunes {
		return fmt.Errorf("the %s is longer than this tool will record (%d characters)", field, MaxTextRunes)
	}
	return nil
}
