package refill

import (
	"encoding/json"
	"strings"
	"testing"
)

// seed builds a register with one consenting patient, for the tests that are
// about something other than consent.
func seed(t *testing.T) (*Register, Patient) {
	t.Helper()
	r := New()
	r.Pharmacy = Pharmacy{Name: "Sunrise Medicals", Market: India}
	patient, err := r.PutPatient(Patient{
		Name:   "Ramesh Kumar",
		Phone:  "9876543210",
		Market: India,
		Consent: Consent{
			Given:         true,
			GivenOn:       MustParseDate("2026-01-01"),
			NoticeGivenOn: MustParseDate("2026-01-01"),
			Channels:      []Channel{ChannelWhatsApp, ChannelSMS},
			Evidence:      "signed slip in the consent folder",
		},
	})
	if err != nil {
		t.Fatalf("seeding a patient: %v", err)
	}
	return r, patient
}

func daily(dose int, times int) Regimen {
	return Regimen{Steps: []RegimenStep{{DoseMilli: dose, TimesPerDay: times}}}
}

// TestTwoStrengthsOfOneMoleculeRunSeparately is the end-to-end form of the key
// rule: a patient stepped up from 5 mg to 10 mg has two supplies, and the
// worklist must give each its own run-out date rather than pooling 60 tablets
// against one daily dose.
func TestTwoStrengthsOfOneMoleculeRunSeparately(t *testing.T) {
	r, patient := seed(t)

	if _, err := r.PutFill(Fill{
		PatientID:     patient.ID,
		Item:          Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: UnitTablet},
		Regimen:       daily(1000, 1),
		DispensedOn:   MustParseDate("2026-01-05"),
		QuantityMilli: 30000,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutFill(Fill{
		PatientID:     patient.ID,
		Item:          Item{Molecule: "Amlodipine", Strength: "10 mg", Unit: UnitTablet},
		Regimen:       daily(1000, 1),
		DispensedOn:   MustParseDate("2026-01-20"),
		QuantityMilli: 14000,
	}); err != nil {
		t.Fatal(err)
	}

	keys := r.ItemKeys(patient.ID)
	if len(keys) != 2 {
		t.Fatalf("got %d supplies, want 2 — the two strengths must not be pooled: %v", len(keys), keys)
	}

	list := r.Build(MustParseDate("2026-01-25"))
	if len(list.Rows) != 2 {
		t.Fatalf("got %d worklist rows, want one per strength", len(list.Rows))
	}
	dates := map[string]string{}
	for _, row := range list.Rows {
		dates[row.Item.Strength] = row.RunsOutOn.String()
	}
	if dates["5 mg"] != "2026-02-04" {
		t.Errorf("the 5 mg supply runs out %q, want 2026-02-04", dates["5 mg"])
	}
	if dates["10 mg"] != "2026-02-03" {
		t.Errorf("the 10 mg supply runs out %q, want 2026-02-03", dates["10 mg"])
	}
	// Pooled, the 44 tablets would have read as 44 days from the 5th and run
	// out on 18 February. Neither strength does.
	for _, row := range list.Rows {
		if row.RunsOutOn.String() == "2026-02-18" {
			t.Error("the two strengths were pooled into one supply")
		}
	}
}

// TestPartialFillShortensTheSupplyAndOwesABalance: the pharmacy had twelve of
// the thirty on the prescription. The supply is twelve days, not thirty, and
// the eighteen still owed are visible.
func TestPartialFillShortensTheSupplyAndOwesABalance(t *testing.T) {
	r, patient := seed(t)

	fill, err := r.PutFill(Fill{
		PatientID:       patient.ID,
		Item:            Item{Molecule: "Metformin", Strength: "500 mg", Unit: UnitTablet},
		Regimen:         daily(1000, 1),
		DispensedOn:     MustParseDate("2026-02-01"),
		QuantityMilli:   12000,
		PrescribedMilli: 30000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !fill.Partial() {
		t.Fatal("twelve dispensed against thirty prescribed is a partial fill")
	}
	if fill.BalanceMilli() != 18000 {
		t.Errorf("balance = %s, want 18 still owed", FormatQuantity(fill.BalanceMilli()))
	}

	list := r.Build(MustParseDate("2026-02-05"))
	if len(list.Rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(list.Rows))
	}
	row := list.Rows[0]
	if row.Supply.Days != 12 {
		t.Errorf("days of supply = %d, want 12 — what was handed over, not what was written", row.Supply.Days)
	}
	if row.RunsOutOn.String() != "2026-02-13" {
		t.Errorf("runs out %s, want 2026-02-13", row.RunsOutOn)
	}
	if !row.Partial || row.BalanceMilli != 18000 {
		t.Errorf("the worklist row should carry the partial fill and its balance, got %v/%d",
			row.Partial, row.BalanceMilli)
	}

	// A full fill owes nothing.
	full := Fill{QuantityMilli: 30000, PrescribedMilli: 30000}
	if full.Partial() || full.BalanceMilli() != 0 {
		t.Error("a fill of the whole prescription is not partial and owes nothing")
	}
	// Not recording what was prescribed is not a partial fill either.
	silent := Fill{QuantityMilli: 12000}
	if silent.Partial() {
		t.Error("a fill with no prescribed quantity recorded cannot be known to be partial")
	}
}

func TestPutPatientValidates(t *testing.T) {
	r := New()
	if _, err := r.PutPatient(Patient{}); err == nil {
		t.Error("a patient with no name must be refused")
	}
	if _, err := r.PutPatient(Patient{Name: "A", Market: "UK"}); err == nil {
		t.Error("a market this tool does not cover must be refused")
	}
	if _, err := r.PutPatient(Patient{Name: "A", Consent: Consent{Given: true}}); err == nil {
		t.Error("consent marked given with no date must be refused")
	}
	if _, err := r.PutPatient(Patient{ID: "p99", Name: "A"}); err == nil {
		t.Error("editing a patient who is not on the register must be refused")
	}

	saved, err := r.PutPatient(Patient{Name: "  Ramesh   Kumar "})
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == "" {
		t.Error("a new patient must be given a reference")
	}
	if saved.Name != "Ramesh Kumar" {
		t.Errorf("name = %q, want the spacing tidied", saved.Name)
	}
	if saved.Market != India {
		t.Errorf("market = %q, want the pharmacy's own", saved.Market)
	}

	saved.Phone = "9876543210"
	again, err := r.PutPatient(saved)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != saved.ID || len(r.Patients) != 1 {
		t.Error("editing a patient must replace the record, not add another")
	}
}

// TestPatientRefNeverCarriesTheName: the reference is what appears anywhere a
// name must not — a log line, an error message, a file name.
func TestPatientRefNeverCarriesTheName(t *testing.T) {
	p := Patient{ID: "p7", Name: "Ramesh Kumar"}
	ref := p.Ref()
	if strings.Contains(strings.ToLower(ref), "ramesh") {
		t.Fatalf("Ref() = %q and carries the patient's name", ref)
	}
	if !strings.Contains(ref, "p7") {
		t.Errorf("Ref() = %q, want it to carry the reference", ref)
	}
}

func TestPutFillValidates(t *testing.T) {
	r, patient := seed(t)
	good := Fill{
		PatientID:     patient.ID,
		Item:          Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: UnitTablet},
		Regimen:       daily(1000, 1),
		DispensedOn:   MustParseDate("2026-02-01"),
		QuantityMilli: 30000,
	}

	bad := map[string]func(Fill) Fill{
		"no patient":            func(f Fill) Fill { f.PatientID = ""; return f },
		"an unknown patient":    func(f Fill) Fill { f.PatientID = "p99"; return f },
		"no medicine name":      func(f Fill) Fill { f.Item.Molecule = ""; return f },
		"no dispensing date":    func(f Fill) Fill { f.DispensedOn = Date{}; return f },
		"no quantity":           func(f Fill) Fill { f.QuantityMilli = 0; return f },
		"a negative quantity":   func(f Fill) Fill { f.QuantityMilli = -1; return f },
		"an absurd quantity":    func(f Fill) Fill { f.QuantityMilli = MaxQuantityMilli + 1; return f },
		"a negative price":      func(f Fill) Fill { f.PriceMinor = -1; return f },
		"an incomplete regimen": func(f Fill) Fill { f.Regimen = Regimen{}; return f },
	}
	for name, mangle := range bad {
		t.Run(name, func(t *testing.T) {
			if _, err := r.PutFill(mangle(good)); err == nil {
				t.Error("wanted an error")
			}
		})
	}

	saved, err := r.PutFill(good)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == "" {
		t.Error("a new fill must be given a reference")
	}
	if err := r.RemoveFill(saved.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveFill(saved.ID); err == nil {
		t.Error("removing a fill that is not there must be refused")
	}
}

// TestErasePatientReallyErases: withdrawal of consent gives the patient the
// right to have their record removed, so there must be one action that removes
// all of it rather than a flag that hides the row.
func TestErasePatientReallyErases(t *testing.T) {
	r, patient := seed(t)
	fill, err := r.PutFill(Fill{
		PatientID:     patient.ID,
		Item:          Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: UnitTablet},
		Regimen:       daily(1000, 1),
		DispensedOn:   MustParseDate("2026-02-01"),
		QuantityMilli: 30000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutOutreach(Outreach{
		PatientID: patient.ID, ItemKey: fill.Item.Key(),
		RunsOutOn: MustParseDate("2026-03-03"), PreparedOn: MustParseDate("2026-02-25"),
	}); err != nil {
		t.Fatal(err)
	}

	removed, err := r.ErasePatient(patient.ID)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Errorf("erasing removed %d fills, want 1", removed)
	}
	if len(r.Patients) != 0 || len(r.Fills) != 0 || len(r.Outreach) != 0 {
		t.Errorf("erasure left %d patients, %d fills, %d reminder records",
			len(r.Patients), len(r.Fills), len(r.Outreach))
	}

	// And nothing of theirs survives a round trip through the data file.
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "Ramesh") {
		t.Error("the patient's name survived erasure in the saved register")
	}
	if strings.Contains(string(raw), "Amlodipine") {
		t.Error("what the patient took survived erasure in the saved register")
	}

	if _, err := r.ErasePatient("p99"); err == nil {
		t.Error("erasing a patient who is not on the register must be refused")
	}
}

// TestNormaliseDropsOrphans: a fill whose patient is gone is health data about
// somebody whose record was erased, and must not survive a reload.
func TestNormaliseDropsOrphans(t *testing.T) {
	r := New()
	r.Fills = []Fill{{ID: "f1", PatientID: "p1", Item: Item{Molecule: "X"}}}
	r.Outreach = []Outreach{{PatientID: "p1", ItemKey: "x", RunsOutOn: MustParseDate("2026-01-01")}}
	r.Normalise()
	if len(r.Fills) != 0 || len(r.Outreach) != 0 {
		t.Errorf("normalising kept %d orphan fills and %d orphan reminders", len(r.Fills), len(r.Outreach))
	}
}

// TestNormaliseRecoversTheIdentifierCounters: a file written by an older build
// has identifiers but no counters, and reissuing p1 would attach one patient's
// fills to another.
func TestNormaliseRecoversTheIdentifierCounters(t *testing.T) {
	r := New()
	r.Patients = []Patient{{ID: "p3", Name: "A"}, {ID: "p7", Name: "B"}}
	r.Fills = []Fill{{ID: "f11", PatientID: "p3", Item: Item{Molecule: "X", Unit: UnitTablet},
		Regimen: daily(1000, 1), DispensedOn: MustParseDate("2026-01-01"), QuantityMilli: 1000}}
	r.NextPatient, r.NextFill = 0, 0
	r.Normalise()

	patient, err := r.PutPatient(Patient{Name: "C"})
	if err != nil {
		t.Fatal(err)
	}
	if patient.ID == "p3" || patient.ID == "p7" {
		t.Fatalf("reissued %s, which is already in use", patient.ID)
	}
	fill, err := r.PutFill(Fill{PatientID: patient.ID,
		Item: Item{Molecule: "Y", Unit: UnitTablet}, Regimen: daily(1000, 1),
		DispensedOn: MustParseDate("2026-01-01"), QuantityMilli: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if fill.ID == "f11" {
		t.Fatal("reissued f11, which is already in use")
	}
}

func TestSettingsValidate(t *testing.T) {
	good := DefaultSettings()
	if err := good.Validate(); err != nil {
		t.Fatalf("the defaults were refused: %v", err)
	}

	bad := good
	bad.LeadDays = -1
	if err := bad.Validate(); err == nil {
		t.Error("a negative lead must be refused")
	}
	bad = good
	bad.HorizonDays = MaxLeadDays + 1
	if err := bad.Validate(); err == nil {
		t.Error("a horizon beyond the limit must be refused")
	}
	bad = good
	bad.Style = "chatty"
	if err := bad.Validate(); err == nil {
		t.Error("a style the tool does not have must be refused")
	}

	// A pharmacy's own closing line is checked against the same line this
	// tool holds itself to, so a reminder cannot be turned into advice.
	bad = good
	bad.Extra = "Please keep taking your tablets."
	if err := bad.Validate(); err == nil {
		t.Error("a closing line that gives medical advice must be refused")
	} else if !strings.Contains(err.Error(), "keep taking") {
		t.Errorf("the error should name the phrase: %v", err)
	}

	bad = good
	bad.Extra = "We open at 9 on Sundays."
	if err := bad.Validate(); err != nil {
		t.Errorf("an ordinary closing line was refused: %v", err)
	}
}

func TestOutreachRecords(t *testing.T) {
	r, patient := seed(t)
	key := Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: UnitTablet}.Key()
	runsOut := MustParseDate("2026-03-03")

	if _, err := r.PutOutreach(Outreach{PatientID: "p99", ItemKey: key, RunsOutOn: runsOut}); err == nil {
		t.Error("a reminder record for an unknown patient must be refused")
	}
	if _, err := r.PutOutreach(Outreach{PatientID: patient.ID, RunsOutOn: runsOut}); err == nil {
		t.Error("a reminder record needs the supply it is about")
	}
	if _, err := r.PutOutreach(Outreach{PatientID: patient.ID, ItemKey: key}); err == nil {
		t.Error("a reminder record needs the run-out date it is about")
	}
	if _, err := r.PutOutreach(Outreach{PatientID: patient.ID, ItemKey: key,
		RunsOutOn: runsOut, Via: "telegram"}); err == nil {
		t.Error("a channel the tool does not know must be refused")
	}

	// Marking something sent without having marked it prepared backfills the
	// prepared date, because it cannot have been sent without being drafted.
	saved, err := r.PutOutreach(Outreach{PatientID: patient.ID, ItemKey: key,
		RunsOutOn: runsOut, SentOn: MustParseDate("2026-02-25"), Via: ChannelWhatsApp})
	if err != nil {
		t.Fatal(err)
	}
	if saved.PreparedOn.String() != "2026-02-25" {
		t.Errorf("preparedOn = %q, want it backfilled from the sent date", saved.PreparedOn)
	}

	// Recording the same reminder twice replaces it rather than stacking.
	if _, err := r.PutOutreach(saved); err != nil {
		t.Fatal(err)
	}
	if len(r.Outreach) != 1 {
		t.Errorf("got %d reminder records, want 1", len(r.Outreach))
	}

	if err := r.ClearOutreach(patient.ID, key, runsOut); err != nil {
		t.Fatal(err)
	}
	if err := r.ClearOutreach(patient.ID, key, runsOut); err == nil {
		t.Error("clearing a record that is not there must be refused")
	}
}
