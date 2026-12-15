package refill

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
)

// ExportFilename is the fixed name of the worklist export.
//
// It is fixed, and it carries no patient name, no medicine name and no date
// that could be read as a clinic visit. A file called
// "ramesh-kumar-metformin.csv" in a downloads folder, an email attachment or a
// shared print queue has already disclosed a health condition before anyone
// opens it, and a filename travels further than the file does. Whoever exports
// it is responsible for where it then goes.
const ExportFilename = "refill-worklist.csv"

// worklistHeader is the column order of the export.
var worklistHeader = []string{
	"patient_ref",
	"patient_name",
	"phone",
	"market",
	"medicine",
	"strength",
	"unit",
	"regimen",
	"last_dispensed_on",
	"quantity",
	"days_of_supply",
	"covers_through",
	"runs_out_on",
	"days_left",
	"level",
	"prescription_required",
	"gap_days",
	"partial_fill_balance",
	"loyalty_points",
	"consent",
	"reminder_prepared_on",
	"reminder_sent_on",
	"reminder_sent_via",
}

// WriteWorklistCSV writes the worklist as a spreadsheet the pharmacist can work
// down at the counter or hand to whoever is making the calls.
//
// The rows carry patient names and medicine names, because a call list without
// them is useless. That is exactly why the file is the pharmacist's to look
// after: it is a list of identified people and what they take, and it leaves
// this tool's control the moment it is saved. The interface says so beside the
// button, and the README says who may read it.
func WriteWorklistCSV(w io.Writer, list Worklist, register *Register) error {
	out := csv.NewWriter(w)
	if err := out.Write(worklistHeader); err != nil {
		return err
	}

	for _, row := range list.Rows {
		patient, _ := register.FindPatient(row.PatientID)
		consent := "active"
		if row.ConsentNote != "" {
			consent = row.ConsentNote
		}
		record := []string{
			row.PatientRef,
			row.PatientName,
			patient.Phone,
			string(row.Market),
			row.Item.Molecule,
			row.Item.Strength,
			string(row.Item.Unit),
			row.Regimen,
			row.DispensedOn.String(),
			FormatQuantity(quantityOf(register, row.FillID)),
			strconv.Itoa(row.Supply.Days),
			row.Supply.CoversThrough.String(),
			row.RunsOutOn.String(),
			strconv.Itoa(row.Status.DaysLeft),
			string(row.Status.Level),
			yesNo(row.RxRequired),
			strconv.Itoa(row.GapDays),
			FormatQuantity(row.BalanceMilli),
			strconv.Itoa(row.Points),
			consent,
			row.PreparedOn.String(),
			row.SentOn.String(),
			string(row.SentVia),
		}
		if err := out.Write(record); err != nil {
			return err
		}
	}

	// The supplies with no computable run-out date go in the same file, with
	// the reason in place of the dates. Leaving them out of the export would
	// hide the patients the pharmacist most needs to think about.
	for _, unknown := range list.Unknowns {
		patient, _ := register.FindPatient(unknown.PatientID)
		record := make([]string, len(worklistHeader))
		record[0] = patient.Ref()
		record[1] = unknown.PatientName
		record[2] = patient.Phone
		record[3] = string(patient.Market)
		record[4] = unknown.Item.Molecule
		record[5] = unknown.Item.Strength
		record[6] = string(unknown.Item.Unit)
		record[7] = unknown.Regimen
		record[8] = unknown.DispensedOn.String()
		record[14] = "unknown: " + unknown.Reason
		if err := out.Write(record); err != nil {
			return err
		}
	}

	out.Flush()
	if err := out.Error(); err != nil {
		return fmt.Errorf("could not write the worklist: %w", err)
	}
	return nil
}

func quantityOf(register *Register, fillID string) int {
	fill, found := register.findFill(fillID)
	if !found {
		return 0
	}
	return fill.QuantityMilli
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
