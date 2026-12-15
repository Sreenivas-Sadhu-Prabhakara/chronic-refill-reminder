package refill

import (
	"net/url"
	"strings"
	"testing"
)

// TestComposeStaysOnTheRightSideOfTheLine is the test that keeps this tool a
// shop's reminder rather than a clinician's instruction.
//
// A pharmacy may tell a patient when the supply it sold them runs out. It may
// not tell them to keep taking it, suggest a dose, or imply that medicine will
// be handed over without whatever a prescription requires. Every drafted
// message is checked against the forbidden list, so a well-meaning edit to the
// wording fails here rather than going out to a patient.
func TestComposeStaysOnTheRightSideOfTheLine(t *testing.T) {
	inputs := []DraftInput{
		{PharmacyName: "Sunrise Medicals", PatientName: "Ramesh", ItemLabel: "Amlodipine 5 mg",
			RunsOutOn: MustParseDate("2026-02-10"), Style: StyleDiscreet},
		{PharmacyName: "Sunrise Medicals", PatientName: "Ramesh", ItemLabel: "Amlodipine 5 mg",
			RunsOutOn: MustParseDate("2026-02-10"), Style: StyleNamed, PrescriptionR: true},
		{PharmacyName: "Botica ni Aling Nena", PatientName: "Maria", ItemLabel: "Metformin 500 mg",
			RunsOutOn: MustParseDate("2026-02-10"), Style: StyleNamed, ShowPoints: true, Points: 340},
		{RunsOutOn: MustParseDate("2026-02-10")}, // nothing filled in at all
		{PharmacyName: "Sunrise Medicals", PatientName: "Ramesh",
			RunsOutOn: MustParseDate("2026-02-10"), Extra: "We open at 9 on Sundays."},
	}
	for _, in := range inputs {
		text := Compose(in)
		if phrase := ForbiddenPhrase(text); phrase != "" {
			t.Errorf("a drafted message contains %q:\n%s", phrase, text)
		}
		if !strings.Contains(text, "not medical advice") {
			t.Errorf("every message says plainly that it is not medical advice:\n%s", text)
		}
		if !strings.Contains(text, "Reply STOP") {
			t.Errorf("every message tells the patient how to stop them:\n%s", text)
		}
		if !strings.Contains(text, in.RunsOutOn.String()) {
			t.Errorf("the message is about a date and must carry it:\n%s", text)
		}
	}
}

// TestComposeDiscreetDoesNotNameTheMedicine: the default wording must not say
// what the patient takes, because the name of a maintenance medicine is a
// diagnosis to anyone who reads the message.
func TestComposeDiscreetDoesNotNameTheMedicine(t *testing.T) {
	in := DraftInput{
		PharmacyName: "Sunrise Medicals",
		PatientName:  "Ramesh",
		ItemLabel:    "Metformin 500 mg",
		RunsOutOn:    MustParseDate("2026-02-10"),
		Style:        StyleDiscreet,
	}
	text := Compose(in)
	if strings.Contains(strings.ToLower(text), "metformin") {
		t.Errorf("the discreet wording named the medicine:\n%s", text)
	}
	if !strings.Contains(text, "repeat item") {
		t.Errorf("the discreet wording should say a repeat item instead:\n%s", text)
	}

	in.Style = StyleNamed
	named := Compose(in)
	if !strings.Contains(named, "Metformin 500 mg") {
		t.Errorf("the named wording should name it:\n%s", named)
	}
}

// TestComposeCarriesThePrescriptionReminder: where the pharmacist has marked an
// item as needing a prescription, the message says to bring it. It never says
// the opposite, and it never offers to hand anything over regardless.
func TestComposeCarriesThePrescriptionReminder(t *testing.T) {
	in := DraftInput{PharmacyName: "Sunrise", RunsOutOn: MustParseDate("2026-02-10"), PrescriptionR: true}
	text := Compose(in)
	if !strings.Contains(text, "bring your prescription") {
		t.Errorf("an item flagged as needing a prescription should say so:\n%s", text)
	}

	in.PrescriptionR = false
	if strings.Contains(Compose(in), "prescription") {
		t.Error("an item not flagged must not mention a prescription either way")
	}
}

func TestComposePoints(t *testing.T) {
	in := DraftInput{PharmacyName: "Sunrise", RunsOutOn: MustParseDate("2026-02-10"), Points: 340}
	if strings.Contains(Compose(in), "340") {
		t.Error("the balance appears only when the pharmacy switched it on")
	}
	in.ShowPoints = true
	if !strings.Contains(Compose(in), "340 points") {
		t.Error("with the scheme switched on the balance appears as a whole number")
	}
}

// TestForbiddenPhrase checks the guard itself catches what it is for.
func TestForbiddenPhrase(t *testing.T) {
	bad := []string{
		"Please keep taking your tablets until you see the doctor.",
		"Do not stop this medicine.",
		"Take one twice a day as before.",
		"We have reserved your medicine, collect without a prescription.",
		"DON'T STOP taking it.",
	}
	for _, text := range bad {
		if ForbiddenPhrase(text) == "" {
			t.Errorf("the guard let this through: %q", text)
		}
	}
	good := []string{
		"Our records show the supply runs to about 2026-02-10.",
		"Please call in if you would like a further supply.",
		"",
	}
	for _, text := range good {
		if phrase := ForbiddenPhrase(text); phrase != "" {
			t.Errorf("the guard flagged %q in a clean message: %q", phrase, text)
		}
	}
}

func TestNormalisePhone(t *testing.T) {
	cases := []struct {
		raw     string
		market  Market
		want    string
		wantErr bool
	}{
		{"+91 98765 43210", India, "919876543210", false},
		{"9876543210", India, "919876543210", false},
		{"09876543210", India, "919876543210", false},
		{"098765-43210", India, "919876543210", false},
		{"919876543210", India, "919876543210", false},
		{"0091 98765 43210", India, "919876543210", false},
		{"+63 917 123 4567", Philippines, "639171234567", false},
		{"0917 123 4567", Philippines, "639171234567", false},
		{"9171234567", Philippines, "639171234567", false},
		{"+1 202 555 0147", India, "12025550147", false},
		{"", India, "", true},
		{"not a number", India, "", true},
		{"12345", India, "", true},      // too short to be either local or international
		{"+1", India, "", true},         // too short internationally
		{"98765 4321", India, "", true}, // nine digits is not an Indian mobile
	}
	for _, c := range cases {
		t.Run(c.raw+"/"+string(c.market), func(t *testing.T) {
			got, err := NormalisePhone(c.raw, c.market)
			if c.wantErr {
				if err == nil {
					t.Fatalf("NormalisePhone(%q) = %q, wanted an error rather than a guess", c.raw, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalisePhone(%q): %v", c.raw, err)
			}
			if got != c.want {
				t.Fatalf("NormalisePhone(%q) = %q, want %q", c.raw, got, c.want)
			}
		})
	}
}

// TestPrepareBuildsOnlyConsentedChannels: a link with the message already typed
// into it is the step before sending, and it must not exist for a patient who
// did not agree to that channel.
func TestPrepareBuildsOnlyConsentedChannels(t *testing.T) {
	asOf := MustParseDate("2026-02-01")
	text := "Hello. Your supply runs to about 2026-02-10."

	whatsAppOnly := Consent{Given: true, GivenOn: MustParseDate("2026-01-01"),
		Channels: []Channel{ChannelWhatsApp}}
	got := Prepare(text, "9876543210", India, whatsAppOnly, asOf)
	if got.WhatsAppURL == "" {
		t.Error("a patient who agreed to WhatsApp should get a WhatsApp link")
	}
	if got.SMSURL != "" || got.TelURL != "" {
		t.Error("no link should be built for a channel the patient did not agree to")
	}
	if !strings.HasPrefix(got.WhatsAppURL, "https://wa.me/919876543210?text=") {
		t.Errorf("the WhatsApp link is %q", got.WhatsAppURL)
	}
	// The text must survive the round trip into the link, or the pharmacist
	// presses send on something they never read.
	parsed, err := url.Parse(got.WhatsAppURL)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Query().Get("text") != text {
		t.Errorf("the link carries %q, want the drafted text unchanged", parsed.Query().Get("text"))
	}

	smsOnly := Consent{Given: true, GivenOn: MustParseDate("2026-01-01"), Channels: []Channel{ChannelSMS}}
	got = Prepare(text, "9876543210", India, smsOnly, asOf)
	if got.WhatsAppURL != "" {
		t.Error("an SMS-only consent must not produce a WhatsApp link")
	}
	if !strings.HasPrefix(got.SMSURL, "sms:+919876543210?&body=") {
		t.Errorf("the SMS link is %q", got.SMSURL)
	}
}

// TestPrepareBlocksWithoutConsent is the gate: no consent, no prepared message,
// and a reason the pharmacist can act on.
func TestPrepareBlocksWithoutConsent(t *testing.T) {
	asOf := MustParseDate("2026-02-01")
	cases := []struct {
		name    string
		consent Consent
	}{
		{"none recorded", Consent{}},
		{"withdrawn", Consent{Given: true, GivenOn: MustParseDate("2026-01-01"),
			WithdrawnOn: MustParseDate("2026-01-20"), Channels: []Channel{ChannelWhatsApp}}},
		{"given after the day being looked at", Consent{Given: true,
			GivenOn: MustParseDate("2026-03-01"), Channels: []Channel{ChannelWhatsApp}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Prepare("anything", "9876543210", India, c.consent, asOf)
			if got.WhatsAppURL != "" || got.SMSURL != "" || got.TelURL != "" {
				t.Error("no link may be prepared without active consent")
			}
			if got.Blocked == "" {
				t.Error("the pharmacist must be told why nothing was prepared")
			}
			if got.Phone != "" {
				t.Error("not even the number should be echoed back without consent")
			}
		})
	}
}

func TestPrepareWithAnUnusablePhoneNumber(t *testing.T) {
	asOf := MustParseDate("2026-02-01")
	consent := Consent{Given: true, GivenOn: MustParseDate("2026-01-01"),
		Channels: []Channel{ChannelWhatsApp, ChannelInPerson}}
	got := Prepare("anything", "ask at counter", India, consent, asOf)
	if got.WhatsAppURL != "" {
		t.Error("a number that cannot be made international must not produce a link")
	}
	if !strings.Contains(got.Blocked, "counter") {
		t.Errorf("with in-person consent the pharmacist should be sent to the counter: %q", got.Blocked)
	}
}

func TestPrepareInPersonOnly(t *testing.T) {
	asOf := MustParseDate("2026-02-01")
	consent := Consent{Given: true, GivenOn: MustParseDate("2026-01-01"),
		Channels: []Channel{ChannelInPerson}}
	got := Prepare("anything", "9876543210", India, consent, asOf)
	if got.WhatsAppURL != "" || got.SMSURL != "" || got.TelURL != "" {
		t.Error("consent to be told at the counter is not consent to be messaged")
	}
	if !strings.Contains(got.Blocked, "counter") {
		t.Errorf("Blocked = %q, want it to send the pharmacist to the counter", got.Blocked)
	}
}
