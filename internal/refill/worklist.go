package refill

import (
	"fmt"
	"sort"
)

// Level is how urgent one supply is on the day being looked at.
type Level string

const (
	// LevelLapsed is a supply that ran out longer ago than the grace period.
	// The patient has most likely gone elsewhere or stopped. It is counted, so
	// the pharmacy can see how many it is losing, but it is not on the call
	// list: a reminder a month late is not a courtesy.
	LevelLapsed Level = "lapsed"
	// LevelOverdue ran out already, inside the grace period.
	LevelOverdue Level = "overdue"
	// LevelDue runs out within the reminder lead — today's calls.
	LevelDue Level = "due"
	// LevelSoon runs out within the planning horizon beyond the lead.
	LevelSoon Level = "soon"
	// LevelOK has time.
	LevelOK Level = "ok"
)

// Status is the verdict on one run-out date, and the only place the rule is
// written.
//
// A supply is in hand through the whole of the day before its run-out date, so
// a run-out date of today means the patient takes their last full dose
// yesterday and has nothing today: nought days left is due, not overdue. The
// day after the run-out date is one day overdue.
type Status struct {
	Level Level `json:"level"`
	// DaysLeft is whole days from the day being looked at to the run-out date:
	// nought on the run-out day itself, negative once it has passed.
	DaysLeft int    `json:"daysLeft"`
	Label    string `json:"label"`
	Colour   string `json:"colour"`
}

// StatusOf prices one run-out date against the pharmacy's settings.
func StatusOf(runsOutOn, asOf Date, s Settings) Status {
	left := DaysBetween(asOf, runsOutOn)
	switch {
	case left < -s.OverdueGraceDays:
		return Status{Level: LevelLapsed, DaysLeft: left, Colour: "grey",
			Label: fmt.Sprintf("ran out %s ago", plural(-left, "day", "days"))}
	case left < 0:
		return Status{Level: LevelOverdue, DaysLeft: left, Colour: "red",
			Label: fmt.Sprintf("ran out %s ago", plural(-left, "day", "days"))}
	case left == 0:
		return Status{Level: LevelDue, DaysLeft: left, Colour: "red", Label: "runs out today"}
	case left <= s.LeadDays:
		return Status{Level: LevelDue, DaysLeft: left, Colour: "red",
			Label: plural(left, "day", "days") + " left"}
	case left <= s.LeadDays+s.HorizonDays:
		return Status{Level: LevelSoon, DaysLeft: left, Colour: "amber",
			Label: plural(left, "day", "days") + " left"}
	default:
		return Status{Level: LevelOK, DaysLeft: left, Colour: "green",
			Label: plural(left, "day", "days") + " left"}
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// Handled is what has happened to a reminder so far. "Prepared" is what this
// tool can honestly claim: it drafted the message and the pharmacist opened it.
// "Sent" is only ever what a person ticked to say they did.
type Handled string

const (
	HandledNothing  Handled = "nothing"
	HandledPrepared Handled = "prepared"
	HandledSent     Handled = "sent"
)

// Row is one supply of one patient on the worklist.
type Row struct {
	PatientID   string `json:"patientId"`
	PatientName string `json:"patientName"`
	PatientRef  string `json:"patientRef"`
	Market      Market `json:"market"`
	ItemKey     string `json:"itemKey"`
	Item        Item   `json:"item"`
	// Regimen is for the pharmacist's screen. It is never in a message.
	Regimen     string `json:"regimen"`
	FillID      string `json:"fillId"`
	DispensedOn Date   `json:"dispensedOn"`
	Supply      Supply `json:"supply"`
	Status      Status `json:"status"`
	RunsOutOn   Date   `json:"runsOutOn"`
	// GapDays is how long the patient went with nothing in hand before the
	// fill this row is about.
	GapDays int `json:"gapDays"`
	// Partial marks a fill where less was dispensed than prescribed, with the
	// balance still owed.
	Partial      bool `json:"partial"`
	BalanceMilli int  `json:"balanceMilli"`
	// RxRequired is the pharmacist's own flag on the fill.
	RxRequired bool `json:"rxRequired"`
	Points     int  `json:"points"`
	// Draft is the message and the links, prepared and not sent.
	Draft Draft `json:"draft"`
	// Handled is what the pharmacist has recorded against this reminder.
	Handled    Handled `json:"handled"`
	PreparedOn Date    `json:"preparedOn"`
	SentOn     Date    `json:"sentOn"`
	SentVia    Channel `json:"sentVia,omitempty"`
	// ConsentNote is why nothing can be prepared, when nothing can.
	ConsentNote string `json:"consentNote,omitempty"`
}

// Unknown is a supply with no computable run-out date. These are listed
// separately and never given a date, however much a date would tidy the screen
// up. A pharmacist can see the item, see why, and decide for themselves whether
// to ring the patient; what they are never shown is a number this tool made up.
type Unknown struct {
	PatientID   string `json:"patientId"`
	PatientName string `json:"patientName"`
	ItemKey     string `json:"itemKey"`
	Item        Item   `json:"item"`
	Regimen     string `json:"regimen"`
	FillID      string `json:"fillId"`
	DispensedOn Date   `json:"dispensedOn"`
	Reason      string `json:"reason"`
}

// Counts summarises a worklist for the strip of figures above it.
type Counts struct {
	Overdue   int `json:"overdue"`
	Due       int `json:"due"`
	Soon      int `json:"soon"`
	OK        int `json:"ok"`
	Lapsed    int `json:"lapsed"`
	Unknown   int `json:"unknown"`
	NoConsent int `json:"noConsent"`
	Prepared  int `json:"prepared"`
	Sent      int `json:"sent"`
	Total     int `json:"total"`
}

// Worklist is what the pharmacist opens the tool to see.
type Worklist struct {
	AsOf     Date      `json:"asOf"`
	Rows     []Row     `json:"rows"`
	Unknowns []Unknown `json:"unknowns"`
	Counts   Counts    `json:"counts"`
}

// Build assembles the worklist for one day.
//
// One row per supply per patient, built from the latest fill of that supply
// whose days of supply could be worked out. Supplies that cannot be worked out
// go in Unknowns with the reason, and get no row and no date.
func (r *Register) Build(asOf Date) Worklist {
	out := Worklist{AsOf: asOf, Rows: []Row{}, Unknowns: []Unknown{}}

	for _, patient := range r.Patients {
		_, balance := r.Points(patient.ID)
		for _, key := range r.ItemKeys(patient.ID) {
			rows := r.CoverageOf(patient.ID, key)
			latest, found := Latest(rows)
			if !found {
				// Every fill of this supply is uncomputable. Report the most
				// recent one, with its reason.
				last := rows[len(rows)-1]
				out.Unknowns = append(out.Unknowns, Unknown{
					PatientID:   patient.ID,
					PatientName: patient.Name,
					ItemKey:     key,
					Item:        last.Item,
					Regimen:     r.regimenOf(last.FillID, last.Item.Unit),
					FillID:      last.FillID,
					DispensedOn: last.DispensedOn,
					Reason:      last.Supply.Reason,
				})
				out.Counts.Unknown++
				continue
			}
			out.Rows = append(out.Rows, r.row(patient, key, latest, balance, asOf))
		}
	}

	sort.SliceStable(out.Rows, func(a, b int) bool {
		if out.Rows[a].RunsOutOn != out.Rows[b].RunsOutOn {
			return out.Rows[a].RunsOutOn.Before(out.Rows[b].RunsOutOn)
		}
		return out.Rows[a].PatientID < out.Rows[b].PatientID
	})
	sort.SliceStable(out.Unknowns, func(a, b int) bool {
		return out.Unknowns[a].PatientID < out.Unknowns[b].PatientID
	})

	for _, row := range out.Rows {
		out.Counts.Total++
		switch row.Status.Level {
		case LevelOverdue:
			out.Counts.Overdue++
		case LevelDue:
			out.Counts.Due++
		case LevelSoon:
			out.Counts.Soon++
		case LevelOK:
			out.Counts.OK++
		case LevelLapsed:
			out.Counts.Lapsed++
		}
		if row.ConsentNote != "" {
			out.Counts.NoConsent++
		}
		switch row.Handled {
		case HandledPrepared:
			out.Counts.Prepared++
		case HandledSent:
			out.Counts.Sent++
		}
	}
	return out
}

// row builds one worklist row, including the draft message.
func (r *Register) row(patient Patient, key string, latest Covered, balance int, asOf Date) Row {
	fill, _ := r.findFill(latest.FillID)
	row := Row{
		PatientID:    patient.ID,
		PatientName:  patient.Name,
		PatientRef:   patient.Ref(),
		Market:       patient.Market,
		ItemKey:      key,
		Item:         latest.Item,
		Regimen:      fill.Regimen.Describe(latest.Item.Unit),
		FillID:       latest.FillID,
		DispensedOn:  latest.DispensedOn,
		Supply:       latest.Supply,
		RunsOutOn:    latest.Supply.RunsOutOn,
		GapDays:      latest.GapDays,
		Partial:      fill.Partial(),
		BalanceMilli: fill.BalanceMilli(),
		RxRequired:   fill.RxRequired,
		Points:       balance,
		Handled:      HandledNothing,
	}
	row.Status = StatusOf(row.RunsOutOn, asOf, r.Settings)
	row.ConsentNote = patient.Consent.Why(asOf)

	text := Compose(DraftInput{
		PharmacyName:  r.Pharmacy.Name,
		PatientName:   patient.Name,
		ItemLabel:     latest.Item.Label(),
		RunsOutOn:     row.RunsOutOn,
		Style:         r.Settings.Style,
		Points:        balance,
		ShowPoints:    r.Settings.ShowPoints && r.Settings.Loyalty.Enabled,
		PrescriptionR: fill.RxRequired,
		Extra:         r.Settings.Extra,
	})
	row.Draft = Prepare(text, patient.Phone, patient.Market, patient.Consent, asOf)

	if record, found := r.FindOutreach(patient.ID, key, row.RunsOutOn); found {
		row.PreparedOn = record.PreparedOn
		row.SentOn = record.SentOn
		row.SentVia = record.Via
		switch {
		case !record.SentOn.Zero():
			row.Handled = HandledSent
		case !record.PreparedOn.Zero():
			row.Handled = HandledPrepared
		}
	}
	return row
}

func (r *Register) findFill(id string) (Fill, bool) {
	for _, fill := range r.Fills {
		if fill.ID == id {
			return fill, true
		}
	}
	return Fill{}, false
}

func (r *Register) regimenOf(fillID string, unit Unit) string {
	fill, found := r.findFill(fillID)
	if !found {
		return ""
	}
	return fill.Regimen.Describe(unit)
}

// Calling is the subset of the worklist a pharmacist works through today:
// everything that has run out inside the grace period or runs out within the
// lead, worst first, with the ones already marked sent at the bottom.
func (w Worklist) Calling() []Row {
	out := make([]Row, 0, len(w.Rows))
	for _, row := range w.Rows {
		if row.Status.Level == LevelOverdue || row.Status.Level == LevelDue {
			out = append(out, row)
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		if (out[a].Handled == HandledSent) != (out[b].Handled == HandledSent) {
			return out[b].Handled == HandledSent
		}
		return out[a].Status.DaysLeft < out[b].Status.DaysLeft
	})
	return out
}
