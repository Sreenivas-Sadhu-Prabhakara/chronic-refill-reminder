package refill

import (
	"fmt"
	"net/url"
	"strings"
)

// Style decides whether a prepared message names the medicine.
//
// It defaults to discreet, and that default is deliberate. The name of a
// maintenance medicine tells anyone who reads it what the patient is being
// treated for; metformin says diabetes and telmisartan says blood pressure as
// plainly as a diagnosis would. An SMS passes through a carrier and a WhatsApp
// message sits on whatever handset picks the phone up, so a reminder that names
// the medicine discloses a health condition to everyone in that chain. The
// discreet wording says a repeat item is running low and nothing more, which is
// all the patient needs to decide to come in.
type Style string

const (
	StyleDiscreet Style = "discreet"
	StyleNamed    Style = "named"
)

// ParseStyle reads a style, defaulting an empty string to discreet.
func ParseStyle(raw string) (Style, error) {
	switch Style(strings.TrimSpace(raw)) {
	case StyleDiscreet, "":
		return StyleDiscreet, nil
	case StyleNamed:
		return StyleNamed, nil
	default:
		return "", fmt.Errorf("%q is not a message style: use discreet or named", raw)
	}
}

// Draft is a reminder the pharmacist is about to send themselves. Nothing in
// this program sends anything: a Draft is text and two links, and the links
// open the pharmacist's own WhatsApp or messaging app with the message already
// typed, on their own device, for them to read and press send.
type Draft struct {
	// Text is the message itself, for copying or for reading down the phone.
	Text string `json:"text"`
	// WhatsAppURL opens WhatsApp with the text ready. Empty when the patient
	// did not consent to WhatsApp or the number could not be put in
	// international form.
	WhatsAppURL string `json:"whatsAppUrl,omitempty"`
	// SMSURL opens the phone's messaging app with the text ready.
	SMSURL string `json:"smsUrl,omitempty"`
	// TelURL dials the patient, for a pharmacy whose patients prefer a call.
	TelURL string `json:"telUrl,omitempty"`
	// Phone is the number the links were built from, in international form.
	Phone string `json:"phone,omitempty"`
	// Blocked says why no links were built, when none were.
	Blocked string `json:"blocked,omitempty"`
}

// DraftInput is everything the wording needs. It deliberately does not carry
// the regimen: see Compose.
type DraftInput struct {
	PharmacyName string
	PatientName  string
	ItemLabel    string
	RunsOutOn    Date
	Style        Style
	// Points is the patient's balance, included only when the pharmacy runs a
	// scheme and has it switched on.
	Points        int
	ShowPoints    bool
	PrescriptionR bool // the pharmacist marked this item as needing a prescription
	// Extra is the pharmacy's own closing line, if they have set one.
	Extra string
}

// Compose writes the reminder.
//
// What this message must not do is as much a part of the specification as what
// it says. It is a message about the calendar, from a shop, and it stays on the
// shop's side of a line it has no business crossing:
//
//   - it never tells the patient to keep taking anything, or not to stop;
//   - it never states, suggests or confirms a dose, which is why DraftInput
//     carries no regimen for this function to read;
//   - it never says the pharmacy will dispense, or has reserved anything,
//     because where a prescription is required that is not the pharmacy's to
//     promise in advance;
//   - it never names a condition, because this tool does not hold one;
//   - it says plainly that it is not the place for a health question.
//
// What is left is the only thing a shop can honestly say: our record says the
// supply we gave you runs to about this date, and we are here if you want more.
func Compose(in DraftInput) string {
	pharmacy := strings.TrimSpace(in.PharmacyName)
	if pharmacy == "" {
		pharmacy = "your pharmacy"
	}
	name := strings.TrimSpace(in.PatientName)

	var b strings.Builder
	if name != "" {
		fmt.Fprintf(&b, "Hello %s. ", name)
	} else {
		b.WriteString("Hello. ")
	}
	fmt.Fprintf(&b, "This is %s.", pharmacy)

	what := "the repeat item we last dispensed to you"
	if in.Style == StyleNamed && strings.TrimSpace(in.ItemLabel) != "" {
		what = strings.TrimSpace(in.ItemLabel)
	}
	fmt.Fprintf(&b, " Our records show the supply of %s runs to about %s.", what, in.RunsOutOn)
	b.WriteString(" If you would like a further supply, please call in or reply to this message.")

	if in.PrescriptionR {
		b.WriteString(" Please bring your prescription, as this item needs one.")
	}
	if in.ShowPoints {
		fmt.Fprintf(&b, " Your loyalty balance is %d points.", in.Points)
	}
	if extra := strings.TrimSpace(in.Extra); extra != "" {
		b.WriteString(" " + extra)
	}
	b.WriteString(" This message is about timing only and is not medical advice —" +
		" please speak to the pharmacist or your doctor about the medicine itself.")
	b.WriteString(" Reply STOP and we will not send these again.")
	return b.String()
}

// forbiddenInMessage is every phrase this tool must never put in a patient's
// message, as the words themselves. It is exported to the tests, which check
// every drafted message against it, so the rule is enforced rather than
// described. A reviewer who adds a cheerful "don't stop your tablets" to the
// wording will get a failing test, which is the point.
var forbiddenInMessage = []string{
	"keep taking",
	"continue taking",
	"carry on taking",
	"do not stop",
	"don't stop",
	"must not stop",
	"never stop",
	"take one",
	"take two",
	"take your",
	"twice a day",
	"once a day",
	"times a day",
	"mg daily",
	"we have reserved",
	"we will dispense",
	"collect without",
	"no prescription needed",
	"no prescription required",
}

// ForbiddenPhrase reports the first phrase from the forbidden list that appears
// in a message, or an empty string when the message is clean.
func ForbiddenPhrase(text string) string {
	lowered := strings.ToLower(text)
	for _, phrase := range forbiddenInMessage {
		if strings.Contains(lowered, phrase) {
			return phrase
		}
	}
	return ""
}

// NormalisePhone puts a number into international form without a plus, which is
// what a wa.me link needs, and tells the caller when it cannot.
//
// A pharmacy's book is full of local numbers: ten digits in India, an
// oh-nine-something mobile in the Philippines. Those are turned into
// international form using the market's dialling code — 91 for India, 63 for
// the Philippines — which is the one assumption here, and it is stated in the
// interface beside every link so a pharmacist with an overseas patient can see
// it and correct the number.
func NormalisePhone(raw string, market Market) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("no phone number recorded")
	}
	international := strings.HasPrefix(trimmed, "+")

	var digits strings.Builder
	for _, r := range trimmed {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	number := digits.String()
	if number == "" {
		return "", fmt.Errorf("%q has no digits in it", raw)
	}
	if strings.HasPrefix(number, "00") {
		international = true
		number = strings.TrimPrefix(number, "00")
	}

	if !international {
		code := "91"
		local := 10
		if market == Philippines {
			code, local = "63", 10
		}
		// A local number is often written with a trunk zero in front.
		trunkless := strings.TrimLeft(number, "0")
		switch {
		case strings.HasPrefix(number, code) && len(number) > local:
			// Already carries the dialling code, just without the plus.
		case len(trunkless) == local:
			number = code + trunkless
		default:
			return "", fmt.Errorf("%q is not a %s number this tool can put into international form — write it with a + and the country code", raw, market.Label())
		}
	}
	if len(number) < 8 || len(number) > 15 {
		return "", fmt.Errorf("%q is not a phone number: an international number is 8 to 15 digits", raw)
	}
	return number, nil
}

// Prepare builds the links for a draft. It builds a link only for a channel the
// patient consented to, and it builds no link at all when consent is not
// active, because a link with the message already typed in it is the one step
// before sending and should not exist for a patient who has not agreed.
func Prepare(text, phone string, market Market, consent Consent, asOf Date) Draft {
	out := Draft{Text: text}
	if reason := consent.Why(asOf); reason != "" {
		out.Blocked = reason
		return out
	}
	number, err := NormalisePhone(phone, market)
	if err != nil {
		if consent.Allows(ChannelInPerson, asOf) {
			out.Blocked = err.Error() + " — consent covers mentioning it when they next come in, so this one is for the counter"
			return out
		}
		out.Blocked = err.Error()
		return out
	}
	out.Phone = "+" + number

	encoded := url.QueryEscape(text)
	if consent.Allows(ChannelWhatsApp, asOf) {
		out.WhatsAppURL = "https://wa.me/" + number + "?text=" + encoded
	}
	if consent.Allows(ChannelSMS, asOf) {
		// The "?&body=" form is the one both iOS and Android messaging apps
		// accept; "?body=" alone is ignored on some iOS versions.
		// shortcut: a few older handsets ignore the body and open an empty
		// message. The text is on screen to copy, so nothing is lost.
		out.SMSURL = "sms:+" + number + "?&body=" + encoded
	}
	if consent.Allows(ChannelCall, asOf) {
		out.TelURL = "tel:+" + number
	}
	if out.WhatsAppURL == "" && out.SMSURL == "" && out.TelURL == "" {
		out.Blocked = "consent does not cover a channel this tool can prepare a message for — " +
			"mention it at the counter instead"
	}
	return out
}
