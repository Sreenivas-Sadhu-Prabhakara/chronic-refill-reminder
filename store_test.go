package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/chronic-refill-reminder/internal/refill"
)

func TestOpenStoreOnAFileThatIsNotThere(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("opening a missing file should start an empty register: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("opening the tool must not create the file until something is saved")
	}
	store.Read(func(r *refill.Register) {
		if len(r.Patients) != 0 {
			t.Error("a fresh register has no patients")
		}
		if r.Settings.LeadDays != refill.DefaultLeadDays {
			t.Errorf("a fresh register starts on the default lead, got %d", r.Settings.LeadDays)
		}
	})
}

// TestSaveIsOwnerOnly is not decoration. The file holds health data about named
// people, so it must not be readable by other accounts on the machine.
func TestSaveIsOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes do not mean the same thing on Windows")
	}
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(func(r *refill.Register) error {
		_, err := r.PutPatient(refill.Patient{Name: "Ramesh Kumar"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("the data file is mode %04o, want 0600 — owner only", mode)
	}
}

func TestSaveAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	var patientID string
	if err := store.Write(func(r *refill.Register) error {
		r.Pharmacy = refill.Pharmacy{Name: "Sunrise Medicals", Market: refill.India}
		patient, err := r.PutPatient(refill.Patient{
			Name:    "Ramesh Kumar",
			Phone:   "9876543210",
			Consent: refill.Consent{Given: true, GivenOn: refill.MustParseDate("2026-01-01")},
		})
		if err != nil {
			return err
		}
		patientID = patient.ID
		_, err = r.PutFill(refill.Fill{
			PatientID:     patient.ID,
			Item:          refill.Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: refill.UnitTablet},
			Regimen:       refill.Regimen{Steps: []refill.RegimenStep{{DoseMilli: 500, TimesPerDay: 2}}},
			DispensedOn:   refill.MustParseDate("2026-02-01"),
			QuantityMilli: 30000,
			PriceMinor:    12050,
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	again, err := OpenStore(path)
	if err != nil {
		t.Fatalf("reloading: %v", err)
	}
	again.Read(func(r *refill.Register) {
		if len(r.Patients) != 1 || r.Patients[0].ID != patientID {
			t.Fatalf("reloaded %d patients", len(r.Patients))
		}
		if len(r.Fills) != 1 {
			t.Fatalf("reloaded %d fills", len(r.Fills))
		}
		// The money and the quantity must come back as the same integers.
		if r.Fills[0].PriceMinor != 12050 {
			t.Errorf("price came back as %d, want 12050", r.Fills[0].PriceMinor)
		}
		if r.Fills[0].QuantityMilli != 30000 {
			t.Errorf("quantity came back as %d, want 30000", r.Fills[0].QuantityMilli)
		}
		// And the run-out date must be the same one on both sides of the file.
		row := r.Build(refill.MustParseDate("2026-02-25"))
		if len(row.Rows) != 1 || row.Rows[0].RunsOutOn.String() != "2026-03-03" {
			t.Errorf("after reloading the supply runs out %v", row.Rows)
		}
	})
}

// TestWriteRollsBackAFailedEdit: a rejected edit must leave the register and
// the file exactly as they were.
func TestWriteRollsBackAFailedEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(func(r *refill.Register) error {
		_, err := r.PutPatient(refill.Patient{Name: "Ramesh Kumar"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := store.Write(func(r *refill.Register) error {
		_, err := r.PutPatient(refill.Patient{}) // no name
		return err
	}); err == nil {
		t.Fatal("an invalid edit should have been refused")
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Error("a refused edit changed the data file")
	}
	store.Read(func(r *refill.Register) {
		if len(r.Patients) != 1 {
			t.Errorf("a refused edit left %d patients", len(r.Patients))
		}
	})
}

func TestOpenStoreOnRubbish(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, []byte("this is not JSON"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a data file that is not JSON must be refused, not silently replaced")
	} else if !strings.Contains(err.Error(), "not valid JSON") {
		t.Errorf("the error should say what is wrong: %v", err)
	}

	// An empty file is a file nothing was ever saved to, and is fine.
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err != nil {
		t.Errorf("an empty data file should start an empty register: %v", err)
	}
}

// TestLoadedFileIsNormalised: a file written by an older build has no settings
// and no counters, and must come back usable rather than with everything at
// nought.
func TestLoadedFileIsNormalised(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	raw, err := json.Marshal(map[string]any{
		"pharmacy": map[string]any{"name": "Sunrise"},
		"patients": []map[string]any{{"id": "p4", "name": "Ramesh"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	store.Read(func(r *refill.Register) {
		if r.Settings.LeadDays != refill.DefaultLeadDays {
			t.Errorf("lead = %d, want the default filled in", r.Settings.LeadDays)
		}
		if r.Settings.Style != refill.StyleDiscreet {
			t.Errorf("style = %q, want discreet", r.Settings.Style)
		}
		if r.Pharmacy.Market != refill.India {
			t.Errorf("market = %q, want a default", r.Pharmacy.Market)
		}
		if r.NextPatient <= 4 {
			t.Errorf("nextPatient = %d, want it past the p4 already in use", r.NextPatient)
		}
	})
}
