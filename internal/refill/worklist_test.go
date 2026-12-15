package refill

import (
	"strings"
	"testing"
)

// TestStatusOfEveryBoundary walks the thresholds one day at a time. A reminder
// that fires a day late is a reminder that did not fire, and the run-out day
// itself is the day the patient has nothing — not the last day they have
// something.
func TestStatusOfEveryBoundary(t *testing.T) {
	asOf := MustParseDate("2026-06-01")
	settings := DefaultSettings() // lead 7, horizon 14, grace 30

	cases := []struct {
		name      string
		runsOutOn string
		wantLevel Level
		wantDays  int
	}{
		{"well clear", "2026-12-01", LevelOK, 183},
		{"a day outside the horizon", "2026-06-23", LevelOK, 22},
		{"exactly the horizon", "2026-06-22", LevelSoon, 21},
		{"inside the horizon", "2026-06-15", LevelSoon, 14},
		{"a day outside the lead", "2026-06-09", LevelSoon, 8},
		{"exactly the lead", "2026-06-08", LevelDue, 7},
		{"inside the lead", "2026-06-04", LevelDue, 3},
		{"tomorrow", "2026-06-02", LevelDue, 1},
		{"runs out today", "2026-06-01", LevelDue, 0},
		{"ran out yesterday", "2026-05-31", LevelOverdue, -1},
		{"a fortnight overdue", "2026-05-18", LevelOverdue, -14},
		{"exactly the end of the grace period", "2026-05-02", LevelOverdue, -30},
		{"a day past the grace period", "2026-05-01", LevelLapsed, -31},
		{"long gone", "2025-06-01", LevelLapsed, -365},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := StatusOf(MustParseDate(c.runsOutOn), asOf, settings)
			if got.Level != c.wantLevel {
				t.Errorf("level = %q, want %q", got.Level, c.wantLevel)
			}
			if got.DaysLeft != c.wantDays {
				t.Errorf("daysLeft = %d, want %d", got.DaysLeft, c.wantDays)
			}
			if got.Label == "" || got.Colour == "" {
				t.Error("every status needs a label and a colour for the board")
			}
		})
	}
}

func TestStatusOfFollowsTheSettings(t *testing.T) {
	asOf := MustParseDate("2026-06-01")
	settings := DefaultSettings()
	settings.LeadDays = 14
	if got := StatusOf(MustParseDate("2026-06-10"), asOf, settings); got.Level != LevelDue {
		t.Errorf("with a 14-day lead, 9 days out is %q, want due", got.Level)
	}
	settings.LeadDays = 0
	if got := StatusOf(MustParseDate("2026-06-02"), asOf, settings); got.Level != LevelSoon {
		t.Errorf("with no lead, tomorrow is %q, want soon", got.Level)
	}
	if got := StatusOf(asOf, asOf, settings); got.Level != LevelDue {
		t.Errorf("the run-out day itself is always due, got %q", got.Level)
	}
}

// TestBuildPutsAnUnknownInItsOwnList is the central honesty rule in the shape
// the pharmacist sees it: an as-needed item appears, with the reason, and never
// with a date.
func TestBuildPutsAnUnknownInItsOwnList(t *testing.T) {
	r, patient := seed(t)
	if _, err := r.PutFill(Fill{
		PatientID:     patient.ID,
		Item:          Item{Molecule: "Salbutamol", Strength: "100 mcg", Unit: UnitDose},
		Regimen:       Regimen{AsNeeded: true, Note: "two puffs when wheezy"},
		DispensedOn:   MustParseDate("2026-02-01"),
		QuantityMilli: 200000,
	}); err != nil {
		t.Fatal(err)
	}

	list := r.Build(MustParseDate("2026-02-20"))
	if len(list.Rows) != 0 {
		t.Fatalf("got %d dated rows, want none — an as-needed item has no run-out date", len(list.Rows))
	}
	if len(list.Unknowns) != 1 {
		t.Fatalf("got %d unknowns, want 1", len(list.Unknowns))
	}
	if list.Counts.Unknown != 1 {
		t.Errorf("counts.unknown = %d, want 1", list.Counts.Unknown)
	}
	unknown := list.Unknowns[0]
	if unknown.Reason == "" {
		t.Error("an unknown must say why")
	}
	if !strings.Contains(unknown.Reason, "as needed") {
		t.Errorf("reason = %q, want it to name the as-needed regimen", unknown.Reason)
	}
	if unknown.Regimen == "" {
		t.Error("the pharmacist should still see the regimen on their own screen")
	}
}

// TestBuildPreparesNothingWithoutConsent: the row still appears, so the
// pharmacist knows to ask, but there is no message and no link.
func TestBuildPreparesNothingWithoutConsent(t *testing.T) {
	r := New()
	r.Pharmacy = Pharmacy{Name: "Sunrise Medicals", Market: India}
	patient, err := r.PutPatient(Patient{Name: "Asha", Phone: "9876543210"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutFill(Fill{
		PatientID:     patient.ID,
		Item:          Item{Molecule: "Telmisartan", Strength: "40 mg", Unit: UnitTablet},
		Regimen:       daily(1000, 1),
		DispensedOn:   MustParseDate("2026-02-01"),
		QuantityMilli: 30000,
	}); err != nil {
		t.Fatal(err)
	}

	list := r.Build(MustParseDate("2026-02-25"))
	if len(list.Rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(list.Rows))
	}
	row := list.Rows[0]
	if row.ConsentNote == "" {
		t.Error("a row with no consent must say so")
	}
	if row.Draft.WhatsAppURL != "" || row.Draft.SMSURL != "" || row.Draft.TelURL != "" {
		t.Error("no link may be prepared for a patient who has not agreed")
	}
	if list.Counts.NoConsent != 1 {
		t.Errorf("counts.noConsent = %d, want 1", list.Counts.NoConsent)
	}
	// The row is still due, because the supply really does run out: the
	// pharmacist needs to know, even though they cannot message.
	if row.Status.Level != LevelDue {
		t.Errorf("level = %q, want due", row.Status.Level)
	}
}

// TestBuildTracksPreparedNotSent is the whole of "auto-send means prepare".
// The tool can say it drafted a message. Only a person can say it went.
func TestBuildTracksPreparedNotSent(t *testing.T) {
	r, patient := seed(t)
	item := Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: UnitTablet}
	if _, err := r.PutFill(Fill{
		PatientID: patient.ID, Item: item, Regimen: daily(1000, 1),
		DispensedOn: MustParseDate("2026-02-01"), QuantityMilli: 30000,
	}); err != nil {
		t.Fatal(err)
	}
	asOf := MustParseDate("2026-02-25")
	runsOut := MustParseDate("2026-03-03")

	list := r.Build(asOf)
	if list.Rows[0].Handled != HandledNothing {
		t.Errorf("a freshly drafted reminder is %q, want nothing recorded yet", list.Rows[0].Handled)
	}
	if list.Rows[0].Draft.Text == "" {
		t.Error("a consenting patient should get a drafted message")
	}
	if list.Rows[0].Draft.WhatsAppURL == "" {
		t.Error("and a link to send it with, on the pharmacist's own device")
	}

	if _, err := r.PutOutreach(Outreach{PatientID: patient.ID, ItemKey: item.Key(),
		RunsOutOn: runsOut, PreparedOn: asOf}); err != nil {
		t.Fatal(err)
	}
	list = r.Build(asOf)
	if list.Rows[0].Handled != HandledPrepared {
		t.Errorf("handled = %q, want prepared", list.Rows[0].Handled)
	}
	if list.Counts.Prepared != 1 || list.Counts.Sent != 0 {
		t.Errorf("counts = %d prepared / %d sent, want 1/0: nothing has been sent",
			list.Counts.Prepared, list.Counts.Sent)
	}

	if _, err := r.PutOutreach(Outreach{PatientID: patient.ID, ItemKey: item.Key(),
		RunsOutOn: runsOut, PreparedOn: asOf, SentOn: asOf, Via: ChannelWhatsApp}); err != nil {
		t.Fatal(err)
	}
	list = r.Build(asOf)
	if list.Rows[0].Handled != HandledSent {
		t.Errorf("handled = %q, want sent once the pharmacist ticked it", list.Rows[0].Handled)
	}
	if list.Counts.Sent != 1 {
		t.Errorf("counts.sent = %d, want 1", list.Counts.Sent)
	}
	if list.Rows[0].SentVia != ChannelWhatsApp {
		t.Errorf("sentVia = %q, want whatsapp", list.Rows[0].SentVia)
	}
}

// TestOutreachRetiresWhenTheRunOutDateMoves: a reminder is marked sent against
// one run-out date. When the patient refills, the date moves and the next
// reminder must start clean rather than inherit the tick.
func TestOutreachRetiresWhenTheRunOutDateMoves(t *testing.T) {
	r, patient := seed(t)
	item := Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: UnitTablet}
	if _, err := r.PutFill(Fill{
		PatientID: patient.ID, Item: item, Regimen: daily(1000, 1),
		DispensedOn: MustParseDate("2026-02-01"), QuantityMilli: 30000,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutOutreach(Outreach{PatientID: patient.ID, ItemKey: item.Key(),
		RunsOutOn: MustParseDate("2026-03-03"), SentOn: MustParseDate("2026-02-25"),
		Via: ChannelWhatsApp}); err != nil {
		t.Fatal(err)
	}

	// The patient comes in and refills.
	if _, err := r.PutFill(Fill{
		PatientID: patient.ID, Item: item, Regimen: daily(1000, 1),
		DispensedOn: MustParseDate("2026-02-28"), QuantityMilli: 30000,
	}); err != nil {
		t.Fatal(err)
	}

	list := r.Build(MustParseDate("2026-03-05"))
	if len(list.Rows) != 1 {
		t.Fatalf("got %d rows, want 1 — the two fills are one supply", len(list.Rows))
	}
	row := list.Rows[0]
	if row.RunsOutOn.String() != "2026-04-02" {
		t.Errorf("runs out %s, want 2026-04-02 — the new supply stacked behind the old", row.RunsOutOn)
	}
	if row.Handled != HandledNothing {
		t.Errorf("handled = %q, want nothing: the tick belonged to the previous run-out date", row.Handled)
	}
}

// TestCallingIsTodaysList: overdue and due only, worst first, with the ones
// already marked sent pushed to the bottom.
func TestCallingIsTodaysList(t *testing.T) {
	r, patient := seed(t)
	type spec struct {
		molecule string
		start    string
		quantity int
	}
	for _, s := range []spec{
		{"Amlodipine", "2026-01-01", 30000},   // runs out 2026-01-31, overdue
		{"Metformin", "2026-02-01", 10000},    // runs out 2026-02-11, due
		{"Atorvastatin", "2026-02-01", 60000}, // runs out 2026-04-02, ok
	} {
		if _, err := r.PutFill(Fill{
			PatientID:     patient.ID,
			Item:          Item{Molecule: s.molecule, Strength: "10 mg", Unit: UnitTablet},
			Regimen:       daily(1000, 1),
			DispensedOn:   MustParseDate(s.start),
			StartOn:       MustParseDate(s.start),
			QuantityMilli: s.quantity,
		}); err != nil {
			t.Fatal(err)
		}
	}

	list := r.Build(MustParseDate("2026-02-06"))
	calling := list.Calling()
	if len(calling) != 2 {
		t.Fatalf("got %d to call, want the overdue one and the due one: %+v", len(calling), calling)
	}
	if calling[0].Item.Molecule != "Amlodipine" {
		t.Errorf("first to call is %q, want the overdue Amlodipine", calling[0].Item.Molecule)
	}
	if list.Counts.Overdue != 1 || list.Counts.Due != 1 || list.Counts.OK != 1 {
		t.Errorf("counts = %+v, want one each of overdue, due and ok", list.Counts)
	}
	if list.Counts.Total != 3 {
		t.Errorf("counts.total = %d, want 3", list.Counts.Total)
	}

	// Once one is marked sent it drops to the bottom of the calling list,
	// where it can still be seen but is out of the way.
	if _, err := r.PutOutreach(Outreach{PatientID: patient.ID,
		ItemKey:   Item{Molecule: "Amlodipine", Strength: "10 mg", Unit: UnitTablet}.Key(),
		RunsOutOn: MustParseDate("2026-01-31"), SentOn: MustParseDate("2026-02-06"),
		Via: ChannelWhatsApp}); err != nil {
		t.Fatal(err)
	}
	calling = r.Build(MustParseDate("2026-02-06")).Calling()
	if calling[len(calling)-1].Item.Molecule != "Amlodipine" {
		t.Errorf("last to call is %q, want the one already sent", calling[len(calling)-1].Item.Molecule)
	}
}

func TestBuildCountsLapsed(t *testing.T) {
	r, patient := seed(t)
	if _, err := r.PutFill(Fill{
		PatientID:     patient.ID,
		Item:          Item{Molecule: "Glimepiride", Strength: "1 mg", Unit: UnitTablet},
		Regimen:       daily(1000, 1),
		DispensedOn:   MustParseDate("2026-01-01"),
		QuantityMilli: 30000,
	}); err != nil {
		t.Fatal(err)
	}
	list := r.Build(MustParseDate("2026-06-01"))
	if list.Counts.Lapsed != 1 {
		t.Errorf("counts.lapsed = %d, want 1 — months past the grace period", list.Counts.Lapsed)
	}
	if len(list.Calling()) != 0 {
		t.Error("a lapsed patient is not on today's calling list")
	}
}

// TestBuildRowRegimenIsForThePharmacistOnly: the regimen is on the row for the
// pharmacist's screen, and must never have leaked into the drafted message.
func TestBuildRowRegimenIsForThePharmacistOnly(t *testing.T) {
	r, patient := seed(t)
	if _, err := r.PutFill(Fill{
		PatientID:     patient.ID,
		Item:          Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: UnitTablet},
		Regimen:       Regimen{Steps: []RegimenStep{{DoseMilli: 500, TimesPerDay: 2}}},
		DispensedOn:   MustParseDate("2026-02-01"),
		QuantityMilli: 30000,
	}); err != nil {
		t.Fatal(err)
	}
	row := r.Build(MustParseDate("2026-02-25")).Rows[0]
	if row.Regimen != "half a tablet twice a day" {
		t.Errorf("the row's regimen reads %q", row.Regimen)
	}
	if strings.Contains(row.Draft.Text, "twice a day") {
		t.Errorf("the dose reached the patient's message:\n%s", row.Draft.Text)
	}
	if phrase := ForbiddenPhrase(row.Draft.Text); phrase != "" {
		t.Errorf("the drafted message contains %q:\n%s", phrase, row.Draft.Text)
	}
}

// TestBuildCarriesPointsAcrossEveryItem: the balance in the message is the
// patient's whole balance, not one supply's.
func TestBuildCarriesPointsAcrossEveryItem(t *testing.T) {
	r, patient := seed(t)
	for _, molecule := range []string{"Amlodipine", "Metformin"} {
		if _, err := r.PutFill(Fill{
			PatientID:     patient.ID,
			Item:          Item{Molecule: molecule, Strength: "5 mg", Unit: UnitTablet},
			Regimen:       daily(1000, 1),
			DispensedOn:   MustParseDate("2026-02-01"),
			QuantityMilli: 30000,
			PriceMinor:    10000, // 100.00
		}); err != nil {
			t.Fatal(err)
		}
	}
	list := r.Build(MustParseDate("2026-02-25"))
	// Two fills: 10 flat + 100 spend each, nothing on time yet.
	want := 220
	for _, row := range list.Rows {
		if row.Points != want {
			t.Errorf("row points = %d, want the patient's whole balance of %d", row.Points, want)
		}
	}
	_, balance := r.Points(patient.ID)
	if balance != want {
		t.Errorf("balance = %d, want %d", balance, want)
	}
}
