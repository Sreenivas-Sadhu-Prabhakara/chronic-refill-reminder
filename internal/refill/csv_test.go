package refill

import (
	"encoding/csv"
	"strings"
	"testing"
)

// TestExportFilenameCarriesNothingIdentifying: a filename travels further than
// the file does — into a downloads folder, an email, a shared print queue — and
// a file called "ramesh-metformin.csv" has disclosed a condition before anyone
// opens it.
func TestExportFilenameCarriesNothingIdentifying(t *testing.T) {
	if strings.ContainsAny(ExportFilename, "%{}") {
		t.Fatalf("the export filename %q looks like a template something could be substituted into", ExportFilename)
	}
	for _, word := range []string{"patient", "metformin", "diabet", "hypertens"} {
		if strings.Contains(strings.ToLower(ExportFilename), word) {
			t.Errorf("the export filename contains %q", word)
		}
	}
	if ExportFilename != "refill-worklist.csv" {
		t.Errorf("ExportFilename = %q", ExportFilename)
	}
}

func TestWriteWorklistCSV(t *testing.T) {
	r, patient := seed(t)
	if _, err := r.PutFill(Fill{
		PatientID:       patient.ID,
		Item:            Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: UnitTablet, Brand: "Amlogard"},
		Regimen:         Regimen{Steps: []RegimenStep{{DoseMilli: 500, TimesPerDay: 2}}},
		DispensedOn:     MustParseDate("2026-02-01"),
		QuantityMilli:   12000,
		PrescribedMilli: 30000,
		PriceMinor:      12050,
		RxRequired:      true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutFill(Fill{
		PatientID:     patient.ID,
		Item:          Item{Molecule: "Salbutamol", Strength: "100 mcg", Unit: UnitDose},
		Regimen:       Regimen{AsNeeded: true, Note: "two puffs when wheezy"},
		DispensedOn:   MustParseDate("2026-02-01"),
		QuantityMilli: 200000,
	}); err != nil {
		t.Fatal(err)
	}

	list := r.Build(MustParseDate("2026-02-10"))
	var out strings.Builder
	if err := WriteWorklistCSV(&out, list, r); err != nil {
		t.Fatal(err)
	}

	rows, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
	if err != nil {
		t.Fatalf("the export is not valid CSV: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want a header, the dated supply and the unknown one", len(rows))
	}
	header := rows[0]
	if len(header) != len(worklistHeader) {
		t.Fatalf("header has %d columns, want %d", len(header), len(worklistHeader))
	}
	for _, row := range rows[1:] {
		if len(row) != len(header) {
			t.Fatalf("a row has %d columns against a header of %d", len(row), len(header))
		}
	}

	index := map[string]int{}
	for i, name := range header {
		index[name] = i
	}
	dated := rows[1]
	if dated[index["medicine"]] != "Amlodipine" {
		t.Errorf("medicine = %q", dated[index["medicine"]])
	}
	if dated[index["days_of_supply"]] != "12" {
		t.Errorf("days_of_supply = %q, want 12 — the partial fill", dated[index["days_of_supply"]])
	}
	if dated[index["runs_out_on"]] != "2026-02-13" {
		t.Errorf("runs_out_on = %q", dated[index["runs_out_on"]])
	}
	if dated[index["partial_fill_balance"]] != "18" {
		t.Errorf("partial_fill_balance = %q, want 18", dated[index["partial_fill_balance"]])
	}
	if dated[index["prescription_required"]] != "yes" {
		t.Errorf("prescription_required = %q", dated[index["prescription_required"]])
	}
	if dated[index["quantity"]] != "12" {
		t.Errorf("quantity = %q", dated[index["quantity"]])
	}
	if dated[index["consent"]] != "active" {
		t.Errorf("consent = %q", dated[index["consent"]])
	}

	// The as-needed supply is in the file, with the reason and no date. A
	// worklist that quietly left it out would hide the patient the pharmacist
	// most needs to think about.
	unknown := rows[2]
	if unknown[index["medicine"]] != "Salbutamol" {
		t.Errorf("the as-needed supply is missing from the export: %v", unknown)
	}
	if unknown[index["runs_out_on"]] != "" {
		t.Errorf("the as-needed supply was given a run-out date of %q", unknown[index["runs_out_on"]])
	}
	if !strings.HasPrefix(unknown[index["level"]], "unknown") {
		t.Errorf("level = %q, want it to say unknown and why", unknown[index["level"]])
	}
}

func TestWriteWorklistCSVOfAnEmptyRegister(t *testing.T) {
	r := New()
	var out strings.Builder
	if err := WriteWorklistCSV(&out, r.Build(Today()), r); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d rows from an empty register, want the header alone", len(rows))
	}
}
