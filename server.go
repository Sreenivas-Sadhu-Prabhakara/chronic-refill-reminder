package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/chronic-refill-reminder/internal/refill"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab reading somebody's medical record out of this one.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/worklist", s.handleWorklist)
	s.mux.HandleFunc("GET /api/patient", s.handlePatient)
	s.mux.HandleFunc("GET /api/worklist.csv", s.handleExport)
	s.mux.HandleFunc("POST /api/supply", s.handleSupply)

	s.mux.HandleFunc("PUT /api/patient", s.handlePutPatient)
	s.mux.HandleFunc("DELETE /api/patient", s.handleErasePatient)
	s.mux.HandleFunc("PUT /api/fill", s.handlePutFill)
	s.mux.HandleFunc("DELETE /api/fill", s.handleDeleteFill)
	s.mux.HandleFunc("PUT /api/outreach", s.handlePutOutreach)
	s.mux.HandleFunc("DELETE /api/outreach", s.handleClearOutreach)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
}

// ---------- reads ----------

type stateResponse struct {
	Today    refill.Date     `json:"today"`
	DataFile string          `json:"dataFile"`
	Pharmacy refill.Pharmacy `json:"pharmacy"`
	Settings refill.Settings `json:"settings"`
	Patients []patientBrief  `json:"patients"`
	Markets  []codeLabel     `json:"markets"`
	Units    []codeLabel     `json:"units"`
	Channels []codeLabel     `json:"channels"`
	Defaults defaultsInfo    `json:"defaults"`
}

type codeLabel struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

type patientBrief struct {
	refill.Patient
	Ref      string `json:"ref"`
	Points   int    `json:"points"`
	Fills    int    `json:"fills"`
	Supplies int    `json:"supplies"`
	// ConsentNote is why no reminder can be prepared for them today.
	ConsentNote string `json:"consentNote,omitempty"`
}

type defaultsInfo struct {
	LeadDays      int                 `json:"leadDays"`
	HorizonDays   int                 `json:"horizonDays"`
	GraceDays     int                 `json:"graceDays"`
	MaxLeadDays   int                 `json:"maxLeadDays"`
	MilliPerUnit  int                 `json:"milliPerUnit"`
	MinorPerMajor int                 `json:"minorPerMajor"`
	Loyalty       refill.LoyaltyRules `json:"loyalty"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	today := refill.Today()
	out := stateResponse{
		Today:    today,
		DataFile: s.store.Path(),
		Patients: []patientBrief{},
		Defaults: defaultsInfo{
			LeadDays:      refill.DefaultLeadDays,
			HorizonDays:   refill.DefaultHorizonDays,
			GraceDays:     refill.DefaultOverdueGraceDays,
			MaxLeadDays:   refill.MaxLeadDays,
			MilliPerUnit:  refill.MilliPerUnit,
			MinorPerMajor: refill.MinorPerMajor,
			Loyalty:       refill.DefaultLoyalty(),
		},
	}
	for _, market := range refill.AllMarkets() {
		out.Markets = append(out.Markets, codeLabel{Code: string(market), Label: market.Label()})
	}
	for _, unit := range refill.AllUnits() {
		out.Units = append(out.Units, codeLabel{Code: string(unit), Label: string(unit)})
	}
	for _, channel := range refill.AllChannels() {
		out.Channels = append(out.Channels, codeLabel{Code: string(channel), Label: channel.Label()})
	}

	s.store.Read(func(register *refill.Register) {
		out.Pharmacy = register.Pharmacy
		out.Settings = register.Settings
		for _, patient := range register.Patients {
			_, points := register.Points(patient.ID)
			out.Patients = append(out.Patients, patientBrief{
				Patient:     patient,
				Ref:         patient.Ref(),
				Points:      points,
				Fills:       len(register.PatientFills(patient.ID)),
				Supplies:    len(register.ItemKeys(patient.ID)),
				ConsentNote: patient.Consent.Why(today),
			})
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleWorklist(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out struct {
		refill.Worklist
		Calling []refill.Row `json:"calling"`
	}
	s.store.Read(func(register *refill.Register) {
		out.Worklist = register.Build(asOf)
		out.Calling = out.Worklist.Calling()
	})
	writeJSON(w, http.StatusOK, out)
}

type patientResponse struct {
	Patient  refill.Patient     `json:"patient"`
	Ref      string             `json:"ref"`
	AsOf     refill.Date        `json:"asOf"`
	Fills    []refill.Fill      `json:"fills"`
	Supplies []supplyGroup      `json:"supplies"`
	Ledger   []refill.LedgerRow `json:"ledger"`
	Points   int                `json:"points"`
	Rows     []refill.Row       `json:"rows"`
	Unknowns []refill.Unknown   `json:"unknowns"`
	Law      string             `json:"law"`
}

type supplyGroup struct {
	ItemKey string           `json:"itemKey"`
	Item    refill.Item      `json:"item"`
	Rows    []refill.Covered `json:"rows"`
}

func (s *Server) handlePatient(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	var out patientResponse
	var found bool
	s.store.Read(func(register *refill.Register) {
		patient, ok := register.FindPatient(id)
		if !ok {
			return
		}
		found = true
		out.Patient = patient
		out.Ref = patient.Ref()
		out.AsOf = asOf
		out.Law = patient.Market.PrivacyLaw()
		out.Fills = register.PatientFills(id)
		out.Supplies = []supplyGroup{}
		for _, key := range register.ItemKeys(id) {
			rows := register.CoverageOf(id, key)
			item := refill.Item{}
			if len(rows) > 0 {
				item = rows[len(rows)-1].Item
			}
			out.Supplies = append(out.Supplies, supplyGroup{ItemKey: key, Item: item, Rows: rows})
		}
		out.Ledger, out.Points = register.Points(id)

		// The patient's own slice of the worklist, so the pharmacist can work
		// from one screen when somebody is standing in front of them.
		list := register.Build(asOf)
		out.Rows = []refill.Row{}
		out.Unknowns = []refill.Unknown{}
		for _, row := range list.Rows {
			if row.PatientID == id {
				out.Rows = append(out.Rows, row)
			}
		}
		for _, unknown := range list.Unknowns {
			if unknown.PatientID == id {
				out.Unknowns = append(out.Unknowns, unknown)
			}
		}
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("no patient with that reference is on the register"))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	// The filename is fixed and carries nothing identifying: see
	// refill.ExportFilename.
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+refill.ExportFilename+`"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the pharmacist simply downloads it again.
	s.store.Read(func(register *refill.Register) {
		_ = refill.WriteWorklistCSV(w, register.Build(asOf), register)
	})
}

// The request types below take quantities, doses and prices as the text the
// form field holds — "1/2", "0.5", "120.50" — and the domain's own parsers turn
// them into the integers it works in. The interface therefore carries no second
// copy of that parsing to drift out of step with the one that is tested, and no
// price is ever a float on either side of the wire.

type stepRequest struct {
	Dose        string `json:"dose"`
	TimesPerDay int    `json:"timesPerDay"`
	Days        int    `json:"days"`
}

type regimenRequest struct {
	AsNeeded bool          `json:"asNeeded"`
	Steps    []stepRequest `json:"steps"`
	Note     string        `json:"note"`
}

func (in regimenRequest) build() (refill.Regimen, error) {
	out := refill.Regimen{AsNeeded: in.AsNeeded, Note: in.Note, Steps: []refill.RegimenStep{}}
	for _, raw := range in.Steps {
		// A step with nothing in it at all is a blank line on the form, not an
		// error: the first step is only filled in when the dose changes.
		if strings.TrimSpace(raw.Dose) == "" && raw.TimesPerDay == 0 && raw.Days == 0 {
			continue
		}
		dose, err := refill.ParseQuantity(raw.Dose)
		if err != nil {
			return refill.Regimen{}, err
		}
		out.Steps = append(out.Steps, refill.RegimenStep{
			DoseMilli:   dose,
			TimesPerDay: raw.TimesPerDay,
			Days:        raw.Days,
		})
	}
	return out, nil
}

type fillRequest struct {
	ID          string         `json:"id"`
	PatientID   string         `json:"patientId"`
	Item        refill.Item    `json:"item"`
	Regimen     regimenRequest `json:"regimen"`
	DispensedOn refill.Date    `json:"dispensedOn"`
	StartOn     refill.Date    `json:"startOn"`
	Quantity    string         `json:"quantity"`
	Prescribed  string         `json:"prescribed"`
	Price       string         `json:"price"`
	RxRequired  bool           `json:"rxRequired"`
	Prescriber  string         `json:"prescriber"`
	Note        string         `json:"note"`
}

func (in fillRequest) build() (refill.Fill, error) {
	regimen, err := in.Regimen.build()
	if err != nil {
		return refill.Fill{}, err
	}
	quantity, err := refill.ParseQuantity(in.Quantity)
	if err != nil {
		return refill.Fill{}, err
	}
	prescribed, err := refill.ParseQuantity(in.Prescribed)
	if err != nil {
		return refill.Fill{}, err
	}
	price, err := refill.ParseMoney(in.Price)
	if err != nil {
		return refill.Fill{}, err
	}
	return refill.Fill{
		ID:              in.ID,
		PatientID:       in.PatientID,
		Item:            in.Item,
		Regimen:         regimen,
		DispensedOn:     in.DispensedOn,
		StartOn:         in.StartOn,
		QuantityMilli:   quantity,
		PrescribedMilli: prescribed,
		PriceMinor:      price,
		RxRequired:      in.RxRequired,
		Prescriber:      in.Prescriber,
		Note:            in.Note,
	}, nil
}

type supplyRequest struct {
	Regimen  regimenRequest `json:"regimen"`
	Quantity string         `json:"quantity"`
	StartOn  refill.Date    `json:"startOn"`
	Unit     refill.Unit    `json:"unit"`
}

type supplyResponse struct {
	Supply refill.Supply `json:"supply"`
	// Explain is the working in a sentence, for the pharmacist to read back to
	// the patient. It is never sent to the patient: it contains the dose.
	Explain string `json:"explain"`
	Regimen string `json:"regimen"`
}

// handleSupply is the standalone calculator: work out a run-out date without
// recording anything. It is the same function the worklist uses, so what the
// calculator shows and what the worklist shows cannot drift apart.
func (s *Server) handleSupply(w http.ResponseWriter, r *http.Request) {
	var in supplyRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	unit, err := refill.ParseUnit(string(in.Unit))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	regimen, err := in.Regimen.build()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	quantity, err := refill.ParseQuantity(in.Quantity)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	supply := refill.DaysOfSupply(regimen, quantity, in.StartOn)
	writeJSON(w, http.StatusOK, supplyResponse{
		Supply:  supply,
		Explain: refill.DescribeSupply(supply, unit),
		Regimen: regimen.Describe(unit),
	})
}

// ---------- writes ----------

func (s *Server) handlePutPatient(w http.ResponseWriter, r *http.Request) {
	var in refill.Patient
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved refill.Patient
	if err := s.store.Write(func(register *refill.Register) error {
		var err error
		saved, err = register.PutPatient(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleErasePatient(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	var fills int
	if err := s.store.Write(func(register *refill.Register) error {
		var err error
		fills, err = register.ErasePatient(id)
		return err
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"erased": id, "fillsRemoved": fills})
}

func (s *Server) handlePutFill(w http.ResponseWriter, r *http.Request) {
	var body fillRequest
	if err := decodeBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	in, err := body.build()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved refill.Fill
	if err := s.store.Write(func(register *refill.Register) error {
		var err error
		saved, err = register.PutFill(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteFill(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(register *refill.Register) error {
		return register.RemoveFill(id)
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

func (s *Server) handlePutOutreach(w http.ResponseWriter, r *http.Request) {
	var in refill.Outreach
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved refill.Outreach
	if err := s.store.Write(func(register *refill.Register) error {
		var err error
		saved, err = register.PutOutreach(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleClearOutreach(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	runsOut, err := refill.ParseDate(query.Get("runsOutOn"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(register *refill.Register) error {
		return register.ClearOutreach(
			strings.TrimSpace(query.Get("patientId")),
			strings.TrimSpace(query.Get("itemKey")),
			runsOut)
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"cleared": query.Get("itemKey")})
}

type settingsRequest struct {
	Pharmacy *refill.Pharmacy `json:"pharmacy"`
	Settings *refill.Settings `json:"settings"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(register *refill.Register) error {
		if in.Settings != nil {
			if err := in.Settings.Validate(); err != nil {
				return err
			}
			register.Settings = *in.Settings
		}
		if in.Pharmacy != nil {
			market, err := refill.ParseMarket(string(in.Pharmacy.Market))
			if err != nil {
				return err
			}
			in.Pharmacy.Market = market
			register.Pharmacy = *in.Pharmacy
		}
		register.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

// asOfParam reads the day being asked about. The interface normally leaves it
// off and gets today, but it can be set to look ahead — "who will need calling
// next week?" — or back.
func asOfParam(r *http.Request) (refill.Date, error) {
	raw := r.URL.Query().Get("asOf")
	if strings.TrimSpace(raw) == "" {
		return refill.Today(), nil
	}
	parsed, err := refill.ParseDate(raw)
	if err != nil {
		return refill.Date{}, err
	}
	if parsed.Zero() {
		return refill.Today(), nil
	}
	return parsed, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
