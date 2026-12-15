package refill

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Pharmacy is who the reminders come from.
type Pharmacy struct {
	Name   string `json:"name"`
	Market Market `json:"market"`
	Phone  string `json:"phone,omitempty"`
}

// Settings is everything the pharmacy can tune. None of it is a rule from any
// authority; all of it is the pharmacy's own practice.
type Settings struct {
	// LeadDays is how far before the run-out date a reminder becomes due.
	LeadDays int `json:"leadDays"`
	// HorizonDays is how much further ahead the worklist shows, so a week's
	// calls can be planned at once.
	HorizonDays int `json:"horizonDays"`
	// OverdueGraceDays is how long a run-out date stays on the worklist after
	// it has passed before the patient is counted as lapsed instead.
	OverdueGraceDays int `json:"overdueGraceDays"`
	// Style decides whether a prepared message names the medicine.
	Style Style `json:"style"`
	// ShowPoints puts the patient's loyalty balance in the message.
	ShowPoints bool `json:"showPoints"`
	// Extra is the pharmacy's own closing line, appended to every message. It
	// is checked against the same forbidden-phrase list as the tool's own
	// wording, so a pharmacy cannot turn a timing reminder into advice.
	Extra   string       `json:"extra,omitempty"`
	Loyalty LoyaltyRules `json:"loyalty"`
}

// DefaultSettings is what a fresh register starts with.
func DefaultSettings() Settings {
	return Settings{
		LeadDays:         DefaultLeadDays,
		HorizonDays:      DefaultHorizonDays,
		OverdueGraceDays: DefaultOverdueGraceDays,
		Style:            StyleDiscreet,
		ShowPoints:       true,
		Loyalty:          DefaultLoyalty(),
	}
}

// Validate refuses settings that cannot mean anything.
func (s Settings) Validate() error {
	for _, rule := range []struct {
		label string
		value int
	}{
		{"reminder lead", s.LeadDays},
		{"planning horizon", s.HorizonDays},
		{"overdue grace period", s.OverdueGraceDays},
	} {
		if rule.value < 0 {
			return fmt.Errorf("the %s cannot be a negative number of days", rule.label)
		}
		if rule.value > MaxLeadDays {
			return fmt.Errorf("the %s at %d days is further than this tool will look (%d days)", rule.label, rule.value, MaxLeadDays)
		}
	}
	if _, err := ParseStyle(string(s.Style)); err != nil {
		return err
	}
	if err := textLimit("closing line", s.Extra); err != nil {
		return err
	}
	if phrase := ForbiddenPhrase(s.Extra); phrase != "" {
		return fmt.Errorf("the closing line contains %q — a refill reminder is about supply timing and must not tell a patient what to take or when", phrase)
	}
	return s.Loyalty.Validate()
}

// Patient is one person on the pharmacy's repeat list.
//
// There is no diagnosis field here, and that is a decision rather than an
// omission. Counting tablets against a dose needs the quantity, the dose and
// the dates; it does not need to know what the patient is being treated for. A
// field that is not collected cannot be leaked, printed in a log, exported by
// mistake or asked for by anyone, so this tool does not collect one.
type Patient struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Phone   string  `json:"phone,omitempty"`
	Market  Market  `json:"market"`
	Consent Consent `json:"consent"`
	// Note is for the counter: "comes in on Sundays", "son collects". It is
	// free text and the tool never reads it.
	Note string `json:"note,omitempty"`
}

// Ref is the patient's non-identifying reference — the only form in which a
// patient appears anywhere outside the interface. Log lines, error messages and
// anything else that might be read by someone who is not at the counter use
// this and never the name.
func (p Patient) Ref() string {
	if p.ID == "" {
		return "patient"
	}
	return "patient " + p.ID
}

// Validate checks a patient record.
func (p Patient) Validate() error {
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("the patient needs a name for the pharmacist to recognise them by")
	}
	if err := textLimit("patient name", p.Name); err != nil {
		return err
	}
	if err := textLimit("phone number", p.Phone); err != nil {
		return err
	}
	if err := textLimit("counter note", p.Note); err != nil {
		return err
	}
	if _, err := ParseMarket(string(p.Market)); err != nil {
		return err
	}
	return p.Consent.Validate()
}

// Normalise tidies a patient record.
func (p Patient) Normalise() Patient {
	p.Name = strings.Join(strings.Fields(p.Name), " ")
	p.Phone = strings.TrimSpace(p.Phone)
	p.Note = strings.TrimSpace(p.Note)
	if market, err := ParseMarket(string(p.Market)); err == nil {
		p.Market = market
	}
	p.Consent = p.Consent.Normalise()
	return p
}

// Fill is one sale: a quantity of one item handed over on one day against one
// regimen.
type Fill struct {
	ID        string  `json:"id"`
	PatientID string  `json:"patientId"`
	Item      Item    `json:"item"`
	Regimen   Regimen `json:"regimen"`
	// DispensedOn is the day it was handed over.
	DispensedOn Date `json:"dispensedOn"`
	// StartOn overrides the day the patient starts taking from this quantity.
	// Left blank, the tool works it out: the day it was dispensed, or the day
	// the previous supply of the same item runs out, whichever is later. Set
	// it when the patient told you how many they still had at home, because
	// they know and the tool does not.
	StartOn Date `json:"startOn"`
	// QuantityMilli is what was actually handed over, in thousandths of a
	// unit. This — not what was prescribed — is what the supply is counted
	// from.
	QuantityMilli int `json:"quantityMilli"`
	// PrescribedMilli is what the prescription asked for, when it differs.
	// Recording it is what makes a partial fill visible: the supply runs out
	// early and the balance is owed.
	PrescribedMilli int `json:"prescribedMilli"`
	// PriceMinor is what the patient paid, in integer minor units.
	PriceMinor int64 `json:"priceMinor"`
	// RxRequired is the pharmacist's own flag that this item needs a valid
	// prescription. This tool holds no schedule of which medicines those are
	// and makes no judgement about it: the flag exists so the reminder and the
	// worklist can say "bring your prescription", never so that anything here
	// decides whether one is needed.
	RxRequired bool `json:"rxRequired"`
	// Prescriber is a free-text note of who prescribed it, for the pharmacy's
	// own record keeping.
	Prescriber string `json:"prescriber,omitempty"`
	Note       string `json:"note,omitempty"`
}

// Partial reports whether less was dispensed than was prescribed.
func (f Fill) Partial() bool {
	return f.PrescribedMilli > 0 && f.QuantityMilli < f.PrescribedMilli
}

// BalanceMilli is how much of the prescription is still owed.
func (f Fill) BalanceMilli() int {
	if !f.Partial() {
		return 0
	}
	return f.PrescribedMilli - f.QuantityMilli
}

// Validate checks a fill.
func (f Fill) Validate() error {
	if strings.TrimSpace(f.PatientID) == "" {
		return errors.New("a fill belongs to a patient")
	}
	if err := f.Item.Validate(); err != nil {
		return err
	}
	if err := f.Regimen.Validate(); err != nil {
		return err
	}
	if f.DispensedOn.Zero() {
		return errors.New("a fill needs the day it was dispensed")
	}
	if f.QuantityMilli <= 0 {
		return errors.New("a fill needs a quantity: how much was actually handed over")
	}
	if f.QuantityMilli > MaxQuantityMilli {
		return errors.New("the quantity is larger than this tool will record")
	}
	if f.PrescribedMilli < 0 || f.PrescribedMilli > MaxQuantityMilli {
		return errors.New("the prescribed quantity is not a quantity this tool will record")
	}
	if f.PriceMinor < 0 {
		return errors.New("a price cannot be negative")
	}
	if f.PriceMinor > MaxAmountMinor {
		return errors.New("the price is larger than this tool will record")
	}
	if err := textLimit("prescriber", f.Prescriber); err != nil {
		return err
	}
	return textLimit("fill note", f.Note)
}

// Normalise tidies a fill.
func (f Fill) Normalise() Fill {
	f.Item = f.Item.Normalise()
	f.PatientID = strings.TrimSpace(f.PatientID)
	f.Prescriber = strings.TrimSpace(f.Prescriber)
	f.Note = strings.TrimSpace(f.Note)
	f.Regimen.Note = strings.TrimSpace(f.Regimen.Note)
	if f.Regimen.Steps == nil {
		f.Regimen.Steps = []RegimenStep{}
	}
	return f
}

// Outreach is the record of a reminder the pharmacist prepared and, separately,
// of one they confirmed they actually sent.
//
// The distinction is the point. This program sends nothing. It can know that it
// drafted a message and that a link was opened; it cannot know that a message
// left the pharmacist's phone, that the number was right, or that anyone read
// it. So "prepared" is recorded by the tool and "sent" is recorded only by a
// person ticking a box to say they did it. A worklist that showed a reminder as
// sent because a program drew one would quietly lose patients while reporting
// that they had all been contacted.
type Outreach struct {
	PatientID string `json:"patientId"`
	// ItemKey is the supply this reminder was about.
	ItemKey string `json:"itemKey"`
	// RunsOutOn is which run-out date it was about. When a patient refills,
	// their run-out date moves and the old record stops matching, so a
	// reminder is never shown as handled for a supply it was not about.
	RunsOutOn  Date    `json:"runsOutOn"`
	PreparedOn Date    `json:"preparedOn"`
	SentOn     Date    `json:"sentOn"`
	Via        Channel `json:"via,omitempty"`
	Note       string  `json:"note,omitempty"`
}

// key is how an outreach record is matched to a worklist row.
func (o Outreach) key() string {
	return o.PatientID + "\x00" + o.ItemKey + "\x00" + o.RunsOutOn.String()
}

// Register is everything the pharmacy has recorded.
type Register struct {
	Pharmacy    Pharmacy   `json:"pharmacy"`
	Settings    Settings   `json:"settings"`
	Patients    []Patient  `json:"patients"`
	Fills       []Fill     `json:"fills"`
	Outreach    []Outreach `json:"outreach"`
	NextPatient int        `json:"nextPatient"`
	NextFill    int        `json:"nextFill"`
}

// New is an empty register with the default settings.
func New() *Register {
	return &Register{
		Pharmacy: Pharmacy{Market: India},
		Settings: DefaultSettings(),
		Patients: []Patient{},
		Fills:    []Fill{},
		Outreach: []Outreach{},
	}
}

// Normalise repairs a register loaded from disk: fills in defaults a file
// written by an older build will not have, tidies every record, and makes sure
// the identifier counters are ahead of every identifier in use.
func (r *Register) Normalise() {
	if r.Patients == nil {
		r.Patients = []Patient{}
	}
	if r.Fills == nil {
		r.Fills = []Fill{}
	}
	if r.Outreach == nil {
		r.Outreach = []Outreach{}
	}
	if market, err := ParseMarket(string(r.Pharmacy.Market)); err == nil {
		r.Pharmacy.Market = market
	}
	r.Pharmacy.Name = strings.Join(strings.Fields(r.Pharmacy.Name), " ")
	if r.Settings.LeadDays == 0 && r.Settings.HorizonDays == 0 && r.Settings.OverdueGraceDays == 0 {
		r.Settings = DefaultSettings()
	}
	if style, err := ParseStyle(string(r.Settings.Style)); err == nil {
		r.Settings.Style = style
	}
	if r.Settings.Loyalty.Validate() != nil {
		r.Settings.Loyalty = DefaultLoyalty()
	}

	for i := range r.Patients {
		r.Patients[i] = r.Patients[i].Normalise()
		r.NextPatient = max(r.NextPatient, numberIn(r.Patients[i].ID)+1)
	}
	for i := range r.Fills {
		r.Fills[i] = r.Fills[i].Normalise()
		r.NextFill = max(r.NextFill, numberIn(r.Fills[i].ID)+1)
	}
	// Drop orphans: a fill or an outreach record whose patient is gone would
	// otherwise keep health data about someone whose record was erased.
	known := map[string]bool{}
	for _, patient := range r.Patients {
		known[patient.ID] = true
	}
	r.Fills = keep(r.Fills, func(f Fill) bool { return known[f.PatientID] })
	r.Outreach = keep(r.Outreach, func(o Outreach) bool { return known[o.PatientID] })
}

// numberIn reads the digits off an identifier like "p12", returning nought when
// there are none.
func numberIn(id string) int {
	digits := strings.TrimLeftFunc(id, func(r rune) bool { return r < '0' || r > '9' })
	n, err := strconv.Atoi(digits)
	if err != nil {
		return 0
	}
	return n
}

func keep[T any](in []T, want func(T) bool) []T {
	out := make([]T, 0, len(in))
	for _, item := range in {
		if want(item) {
			out = append(out, item)
		}
	}
	return out
}

// FindPatient returns the patient with an identifier.
func (r *Register) FindPatient(id string) (Patient, bool) {
	for _, patient := range r.Patients {
		if patient.ID == id {
			return patient, true
		}
	}
	return Patient{}, false
}

// PutPatient adds a patient, or replaces the one with the same identifier. It
// returns the stored record, which carries the identifier when one was issued.
func (r *Register) PutPatient(in Patient) (Patient, error) {
	in = in.Normalise()
	if in.Market == "" {
		in.Market = r.Pharmacy.Market
	}
	if err := in.Validate(); err != nil {
		return Patient{}, err
	}
	if in.ID == "" {
		r.NextPatient++
		in.ID = fmt.Sprintf("p%d", r.NextPatient)
		r.Patients = append(r.Patients, in)
		return in, nil
	}
	for i, existing := range r.Patients {
		if existing.ID == in.ID {
			r.Patients[i] = in
			return in, nil
		}
	}
	return Patient{}, fmt.Errorf("no patient with reference %s is on the register", in.ID)
}

// ErasePatient removes a patient and everything held about them: their fills,
// and every record of a reminder prepared or sent. Both of this tool's markets
// give a person the right to have their data erased when they withdraw their
// consent, so the pharmacist needs one action that actually does it rather than
// a flag that hides the row while the file keeps the data.
func (r *Register) ErasePatient(id string) (int, error) {
	if _, found := r.FindPatient(id); !found {
		return 0, fmt.Errorf("no patient with reference %s is on the register", id)
	}
	before := len(r.Fills)
	r.Patients = keep(r.Patients, func(p Patient) bool { return p.ID != id })
	r.Fills = keep(r.Fills, func(f Fill) bool { return f.PatientID != id })
	r.Outreach = keep(r.Outreach, func(o Outreach) bool { return o.PatientID != id })
	return before - len(r.Fills), nil
}

// PutFill adds a fill, or replaces the one with the same identifier.
func (r *Register) PutFill(in Fill) (Fill, error) {
	in = in.Normalise()
	if err := in.Validate(); err != nil {
		return Fill{}, err
	}
	if _, found := r.FindPatient(in.PatientID); !found {
		return Fill{}, fmt.Errorf("no patient with reference %s is on the register", in.PatientID)
	}
	if in.ID == "" {
		r.NextFill++
		in.ID = fmt.Sprintf("f%d", r.NextFill)
		r.Fills = append(r.Fills, in)
		return in, nil
	}
	for i, existing := range r.Fills {
		if existing.ID == in.ID {
			r.Fills[i] = in
			return in, nil
		}
	}
	return Fill{}, fmt.Errorf("no fill with reference %s is on the register", in.ID)
}

// RemoveFill deletes one fill — a sale entered against the wrong patient, or
// typed twice.
func (r *Register) RemoveFill(id string) error {
	before := len(r.Fills)
	r.Fills = keep(r.Fills, func(f Fill) bool { return f.ID != id })
	if len(r.Fills) == before {
		return fmt.Errorf("no fill with reference %s is on the register", id)
	}
	return nil
}

// PatientFills is every fill for one patient, oldest first.
func (r *Register) PatientFills(patientID string) []Fill {
	out := make([]Fill, 0, 4)
	for _, fill := range r.Fills {
		if fill.PatientID == patientID {
			out = append(out, fill)
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].DispensedOn != out[b].DispensedOn {
			return out[a].DispensedOn.Before(out[b].DispensedOn)
		}
		return out[a].ID < out[b].ID
	})
	return out
}

// ItemKeys lists a patient's supplies — one per molecule, strength and unit —
// in a stable order, so two strengths of the same molecule are two supplies and
// never one.
func (r *Register) ItemKeys(patientID string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, fill := range r.PatientFills(patientID) {
		key := fill.Item.Key()
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// CoverageOf lays out one supply of one patient on the calendar.
func (r *Register) CoverageOf(patientID, itemKey string) []Covered {
	group := make([]Fill, 0, 4)
	for _, fill := range r.PatientFills(patientID) {
		if fill.Item.Key() == itemKey {
			group = append(group, fill)
		}
	}
	return Coverage(group)
}

// AllCoverage is every supply of one patient, keyed by item.
func (r *Register) AllCoverage(patientID string) map[string][]Covered {
	out := map[string][]Covered{}
	for _, key := range r.ItemKeys(patientID) {
		out[key] = r.CoverageOf(patientID, key)
	}
	return out
}

// Points is a patient's loyalty balance: every fill of every item, in the order
// they were dispensed.
func (r *Register) Points(patientID string) ([]LedgerRow, int) {
	rows := []Covered{}
	for _, key := range r.ItemKeys(patientID) {
		rows = append(rows, r.CoverageOf(patientID, key)...)
	}
	return Statement(rows, r.Settings.Loyalty)
}

// FindOutreach returns the record of what has been prepared or sent for one
// reminder.
func (r *Register) FindOutreach(patientID, itemKey string, runsOutOn Date) (Outreach, bool) {
	want := Outreach{PatientID: patientID, ItemKey: itemKey, RunsOutOn: runsOutOn}.key()
	for _, record := range r.Outreach {
		if record.key() == want {
			return record, true
		}
	}
	return Outreach{}, false
}

// PutOutreach records that a reminder was prepared, or that the pharmacist
// confirmed they sent it. It replaces any earlier record for the same reminder.
func (r *Register) PutOutreach(in Outreach) (Outreach, error) {
	if _, found := r.FindPatient(in.PatientID); !found {
		return Outreach{}, fmt.Errorf("no patient with reference %s is on the register", in.PatientID)
	}
	if strings.TrimSpace(in.ItemKey) == "" {
		return Outreach{}, errors.New("a reminder record needs the supply it is about")
	}
	if in.RunsOutOn.Zero() {
		return Outreach{}, errors.New("a reminder record needs the run-out date it is about")
	}
	if in.Via != "" {
		if _, err := ParseChannel(string(in.Via)); err != nil {
			return Outreach{}, err
		}
	}
	if err := textLimit("reminder note", in.Note); err != nil {
		return Outreach{}, err
	}
	if !in.SentOn.Zero() && in.PreparedOn.Zero() {
		in.PreparedOn = in.SentOn
	}
	in.Note = strings.TrimSpace(in.Note)
	for i, existing := range r.Outreach {
		if existing.key() == in.key() {
			r.Outreach[i] = in
			return in, nil
		}
	}
	r.Outreach = append(r.Outreach, in)
	return in, nil
}

// ClearOutreach forgets what was recorded for one reminder, for a pharmacist
// who ticked the wrong row.
func (r *Register) ClearOutreach(patientID, itemKey string, runsOutOn Date) error {
	want := Outreach{PatientID: patientID, ItemKey: itemKey, RunsOutOn: runsOutOn}.key()
	before := len(r.Outreach)
	r.Outreach = keep(r.Outreach, func(o Outreach) bool { return o.key() != want })
	if len(r.Outreach) == before {
		return errors.New("there is no record of that reminder to clear")
	}
	return nil
}
