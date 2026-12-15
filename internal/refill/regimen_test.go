package refill

import (
	"strings"
	"testing"
)

// TestItemKeySeparatesStrengths is the rule that stops the worst arithmetic
// error this tool could make. A patient on two strengths of the same molecule
// has two supplies running on two clocks. Adding them together and dividing by
// one daily dose would produce a single confident run-out date that is wrong
// for both.
func TestItemKeySeparatesStrengths(t *testing.T) {
	five := Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: UnitTablet}
	ten := Item{Molecule: "Amlodipine", Strength: "10 mg", Unit: UnitTablet}
	if five.Key() == ten.Key() {
		t.Fatal("5 mg and 10 mg of the same molecule must be two supplies, not one")
	}

	// The same strength written differently is one supply, not several. A
	// pharmacist typing "5mg" on Tuesday and "5 MG" on Friday has dispensed
	// the same thing, and three keys would mean three wrong dates.
	for _, written := range []string{"5mg", "5 MG", " 5  mg ", "5 Mg"} {
		other := Item{Molecule: "amlodipine", Strength: written, Unit: UnitTablet}
		if other.Key() != five.Key() {
			t.Errorf("%q keyed as %q, want the same supply as %q", written, other.Key(), five.Key())
		}
	}

	// A different form is a different supply even at the same strength.
	syrup := Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: UnitML}
	if syrup.Key() == five.Key() {
		t.Error("the same strength in a different form is a different supply")
	}

	// The brand is on the box, not in the identity: a switch of manufacturer
	// continues the same supply and must not restart the clock.
	branded := Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: UnitTablet, Brand: "Amlogard"}
	if branded.Key() != five.Key() {
		t.Error("the same molecule and strength from a different maker is the same supply")
	}
}

func TestItemValidate(t *testing.T) {
	if err := (Item{Strength: "5 mg", Unit: UnitTablet}).Validate(); err == nil {
		t.Error("an item with no name must be refused")
	}
	if err := (Item{Molecule: "Amlodipine", Unit: "grams"}).Validate(); err == nil {
		t.Error("an item in a unit this tool does not count must be refused")
	}
	if err := (Item{Molecule: strings.Repeat("x", MaxTextRunes+1)}).Validate(); err == nil {
		t.Error("a name longer than the limit must be refused")
	}
	if err := (Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: UnitTablet}).Validate(); err != nil {
		t.Errorf("a complete item was refused: %v", err)
	}
}

func TestRegimenValidate(t *testing.T) {
	cases := []struct {
		name    string
		in      Regimen
		wantErr bool
	}{
		{"one open-ended step", Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1}}}, false},
		{"half a tablet twice a day", Regimen{Steps: []RegimenStep{{DoseMilli: 500, TimesPerDay: 2}}}, false},
		{"a bounded step then an open-ended one", Regimen{Steps: []RegimenStep{
			{DoseMilli: 2000, TimesPerDay: 1, Days: 7},
			{DoseMilli: 1000, TimesPerDay: 1},
		}}, false},
		{"as needed with a note", Regimen{AsNeeded: true, Note: "up to three a day"}, false},
		{"no steps at all", Regimen{}, true},
		{"as needed with a schedule as well", Regimen{AsNeeded: true, Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1}}}, true},
		{"no dose", Regimen{Steps: []RegimenStep{{TimesPerDay: 1}}}, true},
		{"no frequency", Regimen{Steps: []RegimenStep{{DoseMilli: 1000}}}, true},
		{"a negative dose", Regimen{Steps: []RegimenStep{{DoseMilli: -1000, TimesPerDay: 1}}}, true},
		{"taken more often than is possible", Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 48}}}, true},
		{"a dose larger than the tool records", Regimen{Steps: []RegimenStep{{DoseMilli: MaxDoseMilli + 1, TimesPerDay: 1}}}, true},
		{"the only step bounded", Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1, Days: 10}}}, true},
		{"the last of two steps bounded", Regimen{Steps: []RegimenStep{
			{DoseMilli: 2000, TimesPerDay: 1, Days: 7},
			{DoseMilli: 1000, TimesPerDay: 1, Days: 7},
		}}, true},
		{"a middle step with no number of days", Regimen{Steps: []RegimenStep{
			{DoseMilli: 2000, TimesPerDay: 1},
			{DoseMilli: 1000, TimesPerDay: 1},
		}}, true},
		{"a step longer than the tool computes", Regimen{Steps: []RegimenStep{
			{DoseMilli: 1000, TimesPerDay: 1, Days: MaxStepDays + 1},
			{DoseMilli: 1000, TimesPerDay: 1},
		}}, true},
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

func TestRegimenTooManySteps(t *testing.T) {
	steps := make([]RegimenStep, MaxRegimenSteps+1)
	for i := range steps {
		steps[i] = RegimenStep{DoseMilli: 1000, TimesPerDay: 1, Days: 1}
	}
	steps[len(steps)-1].Days = 0
	if err := (Regimen{Steps: steps}).Validate(); err == nil {
		t.Error("a regimen with more steps than the limit must be refused")
	}
}

func TestRegimenDescribe(t *testing.T) {
	cases := []struct {
		in   Regimen
		want string
	}{
		{Regimen{Steps: []RegimenStep{{DoseMilli: 1000, TimesPerDay: 1}}}, "1 tablet once a day"},
		{Regimen{Steps: []RegimenStep{{DoseMilli: 500, TimesPerDay: 2}}}, "half a tablet twice a day"},
		{Regimen{Steps: []RegimenStep{{DoseMilli: 2000, TimesPerDay: 3}}}, "2 tablets 3 times a day"},
		{Regimen{Steps: []RegimenStep{
			{DoseMilli: 2000, TimesPerDay: 1, Days: 7},
			{DoseMilli: 1000, TimesPerDay: 1},
		}}, "2 tablets once a day for 7 days, then 1 tablet once a day"},
		{Regimen{AsNeeded: true, Note: "when needed, up to 3 a day"}, "as needed — when needed, up to 3 a day"},
		{Regimen{AsNeeded: true}, "as needed"},
	}
	for _, c := range cases {
		if got := c.in.Describe(UnitTablet); got != c.want {
			t.Errorf("Describe() = %q, want %q", got, c.want)
		}
	}
}

func TestRegimenSteady(t *testing.T) {
	if got := (Regimen{Steps: []RegimenStep{
		{DoseMilli: 2000, TimesPerDay: 2, Days: 7},
		{DoseMilli: 500, TimesPerDay: 2},
	}}).Steady(); got != 1000 {
		t.Errorf("Steady = %d, want the open-ended step's daily dose of 1000", got)
	}
	if got := (Regimen{AsNeeded: true}).Steady(); got != 0 {
		t.Errorf("an as-needed regimen has no steady daily dose, got %d", got)
	}
}
