package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/chronic-refill-reminder/internal/refill"
)

func newTestServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	dir := t.TempDir()
	store, err := OpenStore(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatalf("opening a store: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	return NewServer(store, fs.FS(ui)), store
}

func do(t *testing.T, s *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = strings.NewReader(string(raw))
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, target, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

func TestStateAndInterface(t *testing.T) {
	s, store := newTestServer(t)

	rec := do(t, s, "GET", "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d", rec.Code)
	}
	// The headers that stop another tab reading a medical record out of this
	// one are on every response, including the page itself.
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
		"Cache-Control":          "no-store",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}

	rec = do(t, s, "GET", "/api/state", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/state = %d", rec.Code)
	}
	out := decode[stateResponse](t, rec)
	if out.DataFile != store.Path() {
		t.Errorf("dataFile = %q, want %q", out.DataFile, store.Path())
	}
	if out.Today.Zero() {
		t.Error("state must carry today's date")
	}
	if len(out.Markets) != 2 || len(out.Units) == 0 || len(out.Channels) == 0 {
		t.Error("state must carry the markets, units and channels the interface offers")
	}
	if out.Settings.Style != refill.StyleDiscreet {
		t.Errorf("a fresh register's style is %q, want discreet", out.Settings.Style)
	}
	if out.Patients == nil {
		t.Error("patients must be an empty list, not null, so the interface can iterate it")
	}
}

// seedViaAPI drives the API the way the interface does, which is also the only
// way the request types get exercised.
func seedViaAPI(t *testing.T, s *Server) refill.Patient {
	t.Helper()
	rec := do(t, s, "PUT", "/api/patient", map[string]any{
		"name":   "Ramesh Kumar",
		"phone":  "9876543210",
		"market": "IN",
		"consent": map[string]any{
			"given":         true,
			"givenOn":       "2026-01-01",
			"noticeGivenOn": "2026-01-01",
			"channels":      []string{"whatsapp"},
			"evidence":      "signed slip in the folder",
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/patient = %d: %s", rec.Code, rec.Body.String())
	}
	return decode[refill.Patient](t, rec)
}

// TestFillTakesQuantitiesAsText is why the request types exist: the form sends
// "1/2" and "120.50" and the domain's own parsers turn them into integers, so
// the interface carries no second copy of that parsing.
func TestFillTakesQuantitiesAsText(t *testing.T) {
	s, _ := newTestServer(t)
	patient := seedViaAPI(t, s)

	rec := do(t, s, "PUT", "/api/fill", map[string]any{
		"patientId": patient.ID,
		"item":      map[string]any{"molecule": "Amlodipine", "strength": "5 mg", "unit": "tablet"},
		"regimen": map[string]any{
			"steps": []map[string]any{
				{"dose": "", "timesPerDay": 0, "days": 0}, // the blank first line
				{"dose": "1/2", "timesPerDay": 2, "days": 0},
			},
		},
		"dispensedOn": "2026-02-01",
		"quantity":    "30",
		"price":       "120.50",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/fill = %d: %s", rec.Code, rec.Body.String())
	}
	fill := decode[refill.Fill](t, rec)
	if fill.QuantityMilli != 30000 {
		t.Errorf("quantity = %d, want 30000 thousandths", fill.QuantityMilli)
	}
	if fill.PriceMinor != 12050 {
		t.Errorf("price = %d, want 12050 minor units", fill.PriceMinor)
	}
	if len(fill.Regimen.Steps) != 1 {
		t.Fatalf("got %d regimen steps, want the blank line dropped", len(fill.Regimen.Steps))
	}
	if fill.Regimen.Steps[0].DoseMilli != 500 {
		t.Errorf("dose = %d, want 500 — half a tablet", fill.Regimen.Steps[0].DoseMilli)
	}

	// A quantity that is not a quantity is refused at the boundary with a
	// message the pharmacist can read, not stored as nought.
	rec = do(t, s, "PUT", "/api/fill", map[string]any{
		"patientId":   patient.ID,
		"item":        map[string]any{"molecule": "Amlodipine", "strength": "5 mg", "unit": "tablet"},
		"regimen":     map[string]any{"steps": []map[string]any{{"dose": "1", "timesPerDay": 1}}},
		"dispensedOn": "2026-02-01",
		"quantity":    "a strip",
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("a quantity of %q = %d, want 400", "a strip", rec.Code)
	}
}

func TestWorklistEndpoint(t *testing.T) {
	s, _ := newTestServer(t)
	patient := seedViaAPI(t, s)
	if rec := do(t, s, "PUT", "/api/fill", map[string]any{
		"patientId":   patient.ID,
		"item":        map[string]any{"molecule": "Amlodipine", "strength": "5 mg", "unit": "tablet"},
		"regimen":     map[string]any{"steps": []map[string]any{{"dose": "1", "timesPerDay": 1}}},
		"dispensedOn": "2026-02-01",
		"quantity":    "30",
	}); rec.Code != http.StatusOK {
		t.Fatalf("seeding a fill: %s", rec.Body.String())
	}

	rec := do(t, s, "GET", "/api/worklist?asOf=2026-02-25", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/worklist = %d", rec.Code)
	}
	var out struct {
		refill.Worklist
		Calling []refill.Row `json:"calling"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(out.Rows))
	}
	row := out.Rows[0]
	if row.RunsOutOn.String() != "2026-03-03" {
		t.Errorf("runs out %s, want 2026-03-03", row.RunsOutOn)
	}
	if row.Draft.Text == "" || row.Draft.WhatsAppURL == "" {
		t.Error("a consenting patient gets a drafted message and a link to send it with")
	}
	if phrase := refill.ForbiddenPhrase(row.Draft.Text); phrase != "" {
		t.Errorf("the API served a message containing %q", phrase)
	}
	if row.Handled != refill.HandledNothing {
		t.Errorf("handled = %q, want nothing — the tool has sent nothing", row.Handled)
	}
	if len(out.Calling) != 1 {
		t.Errorf("got %d on the calling list, want 1", len(out.Calling))
	}

	if rec := do(t, s, "GET", "/api/worklist?asOf=not-a-date", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("a bad asOf = %d, want 400", rec.Code)
	}
}

func TestSupplyCalculatorEndpoint(t *testing.T) {
	s, _ := newTestServer(t)

	rec := do(t, s, "POST", "/api/supply", map[string]any{
		"quantity": "30",
		"startOn":  "2026-01-01",
		"unit":     "tablet",
		"regimen": map[string]any{
			"steps": []map[string]any{
				{"dose": "2", "timesPerDay": 1, "days": 7},
				{"dose": "1", "timesPerDay": 1},
			},
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/supply = %d: %s", rec.Code, rec.Body.String())
	}
	out := decode[supplyResponse](t, rec)
	if !out.Supply.Known || out.Supply.Days != 23 {
		t.Errorf("days = %d (known %v), want 23", out.Supply.Days, out.Supply.Known)
	}
	if out.Supply.RunsOutOn.String() != "2026-01-24" {
		t.Errorf("runs out %s, want 2026-01-24", out.Supply.RunsOutOn)
	}
	if out.Explain == "" || out.Regimen == "" {
		t.Error("the calculator should show its working")
	}

	// An as-needed item comes back unknown with the reason, and with no date.
	rec = do(t, s, "POST", "/api/supply", map[string]any{
		"quantity": "30", "startOn": "2026-01-01", "unit": "tablet",
		"regimen": map[string]any{"asNeeded": true, "note": "when needed"},
	})
	out = decode[supplyResponse](t, rec)
	if out.Supply.Known {
		t.Error("an as-needed item must come back unknown")
	}
	if out.Supply.RunsOutOn.String() != "" {
		t.Errorf("an unknown supply came back with a run-out date of %q", out.Supply.RunsOutOn)
	}
	if out.Supply.Reason == "" {
		t.Error("an unknown supply must say why")
	}
}

func TestOutreachEndpoints(t *testing.T) {
	s, _ := newTestServer(t)
	patient := seedViaAPI(t, s)
	if rec := do(t, s, "PUT", "/api/fill", map[string]any{
		"patientId":   patient.ID,
		"item":        map[string]any{"molecule": "Amlodipine", "strength": "5 mg", "unit": "tablet"},
		"regimen":     map[string]any{"steps": []map[string]any{{"dose": "1", "timesPerDay": 1}}},
		"dispensedOn": "2026-02-01",
		"quantity":    "30",
	}); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	key := refill.Item{Molecule: "Amlodipine", Strength: "5 mg", Unit: refill.UnitTablet}.Key()

	rec := do(t, s, "PUT", "/api/outreach", map[string]any{
		"patientId": patient.ID, "itemKey": key,
		"runsOutOn": "2026-03-03", "preparedOn": "2026-02-25",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/outreach = %d: %s", rec.Code, rec.Body.String())
	}

	rec = do(t, s, "GET", "/api/worklist?asOf=2026-02-25", nil)
	var out struct {
		Rows   []refill.Row  `json:"rows"`
		Counts refill.Counts `json:"counts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Rows[0].Handled != refill.HandledPrepared {
		t.Errorf("handled = %q, want prepared", out.Rows[0].Handled)
	}
	if out.Counts.Sent != 0 {
		t.Errorf("counts.sent = %d — nothing has been sent", out.Counts.Sent)
	}

	rec = do(t, s, "DELETE", "/api/outreach?patientId="+patient.ID+"&itemKey="+key+"&runsOutOn=2026-03-03", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/outreach = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := do(t, s, "DELETE", "/api/outreach?patientId="+patient.ID+"&itemKey="+key+"&runsOutOn=2026-03-03", nil); rec.Code != http.StatusNotFound {
		t.Errorf("clearing twice = %d, want 404", rec.Code)
	}
}

// TestErasePatientEndpoint: the right a patient has when they withdraw.
func TestErasePatientEndpoint(t *testing.T) {
	s, store := newTestServer(t)
	patient := seedViaAPI(t, s)
	if rec := do(t, s, "PUT", "/api/fill", map[string]any{
		"patientId":   patient.ID,
		"item":        map[string]any{"molecule": "Amlodipine", "strength": "5 mg", "unit": "tablet"},
		"regimen":     map[string]any{"steps": []map[string]any{{"dose": "1", "timesPerDay": 1}}},
		"dispensedOn": "2026-02-01",
		"quantity":    "30",
	}); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}

	rec := do(t, s, "DELETE", "/api/patient?id="+patient.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/patient = %d: %s", rec.Code, rec.Body.String())
	}

	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "Ramesh") || strings.Contains(string(raw), "Amlodipine") {
		t.Error("the data file still holds the erased patient's record")
	}
	if rec := do(t, s, "DELETE", "/api/patient?id="+patient.ID, nil); rec.Code != http.StatusNotFound {
		t.Errorf("erasing twice = %d, want 404", rec.Code)
	}
}

func TestSettingsEndpointRefusesAdvice(t *testing.T) {
	s, _ := newTestServer(t)

	rec := do(t, s, "PUT", "/api/settings", map[string]any{
		"settings": map[string]any{
			"leadDays": 10, "horizonDays": 20, "overdueGraceDays": 30,
			"style": "named", "showPoints": true,
			"extra":   "Please keep taking your tablets.",
			"loyalty": map[string]any{"enabled": true, "pointsPerFill": 10, "pointsPerUnit": 1, "onTimeBonus": 20},
		},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("a closing line that gives advice = %d, want 400", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "keep taking") {
		t.Errorf("the error should name the phrase: %s", rec.Body.String())
	}

	rec = do(t, s, "PUT", "/api/settings", map[string]any{
		"pharmacy": map[string]any{"name": "Sunrise Medicals", "market": "PH"},
		"settings": map[string]any{
			"leadDays": 10, "horizonDays": 20, "overdueGraceDays": 30,
			"style": "named", "showPoints": true, "extra": "We open at 9 on Sundays.",
			"loyalty": map[string]any{"enabled": true, "pointsPerFill": 5, "pointsPerUnit": 2, "onTimeBonus": 50},
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/settings = %d: %s", rec.Code, rec.Body.String())
	}
	out := decode[stateResponse](t, rec)
	if out.Pharmacy.Name != "Sunrise Medicals" || out.Pharmacy.Market != refill.Philippines {
		t.Errorf("pharmacy = %+v", out.Pharmacy)
	}
	if out.Settings.LeadDays != 10 || out.Settings.Loyalty.OnTimeBonus != 50 {
		t.Errorf("settings = %+v", out.Settings)
	}
}

func TestExportEndpoint(t *testing.T) {
	s, _ := newTestServer(t)
	patient := seedViaAPI(t, s)
	if rec := do(t, s, "PUT", "/api/fill", map[string]any{
		"patientId":   patient.ID,
		"item":        map[string]any{"molecule": "Amlodipine", "strength": "5 mg", "unit": "tablet"},
		"regimen":     map[string]any{"steps": []map[string]any{{"dose": "1", "timesPerDay": 1}}},
		"dispensedOn": "2026-02-01",
		"quantity":    "30",
	}); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}

	rec := do(t, s, "GET", "/api/worklist.csv?asOf=2026-02-25", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/worklist.csv = %d", rec.Code)
	}
	disposition := rec.Header().Get("Content-Disposition")
	if !strings.Contains(disposition, refill.ExportFilename) {
		t.Errorf("Content-Disposition = %q, want the fixed filename", disposition)
	}
	// The filename must carry nothing identifying, whatever is in the file.
	if strings.Contains(strings.ToLower(disposition), "ramesh") ||
		strings.Contains(strings.ToLower(disposition), "amlodipine") {
		t.Errorf("the download filename names a patient or a medicine: %q", disposition)
	}
	if !strings.Contains(rec.Body.String(), "Amlodipine") {
		t.Error("the worklist itself should carry the medicine — it is the pharmacist's call list")
	}
}

func TestPatientEndpoint(t *testing.T) {
	s, _ := newTestServer(t)
	patient := seedViaAPI(t, s)

	rec := do(t, s, "GET", "/api/patient?id="+patient.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/patient = %d", rec.Code)
	}
	out := decode[patientResponse](t, rec)
	if out.Patient.ID != patient.ID {
		t.Errorf("got patient %q", out.Patient.ID)
	}
	if out.Law != "Digital Personal Data Protection Act, 2023" {
		t.Errorf("law = %q", out.Law)
	}
	if out.Fills == nil || out.Supplies == nil || out.Rows == nil || out.Unknowns == nil {
		t.Error("every list must be empty rather than null so the interface can iterate it")
	}

	if rec := do(t, s, "GET", "/api/patient?id=p99", nil); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown patient = %d, want 404", rec.Code)
	}
}

func TestBadRequestsAreRefused(t *testing.T) {
	s, _ := newTestServer(t)
	cases := []struct {
		method, target, body string
	}{
		{"PUT", "/api/patient", `{"name":"A","nonsense":1}`}, // unknown field
		{"PUT", "/api/patient", `not json`},
		{"PUT", "/api/fill", `{"patientId":"p1"}`}, // no such patient
		{"PUT", "/api/settings", `{"settings":{"leadDays":-1}}`},
		{"DELETE", "/api/fill", ``},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, c.target, strings.NewReader(c.body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code < 400 {
			t.Errorf("%s %s with %q = %d, want a refusal", c.method, c.target, c.body, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "error") {
			t.Errorf("%s %s: the refusal should say why: %s", c.method, c.target, rec.Body.String())
		}
	}
}
