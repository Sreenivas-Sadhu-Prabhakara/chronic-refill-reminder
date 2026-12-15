package refill

import (
	"strings"
	"testing"
)

func TestConsentActive(t *testing.T) {
	given := MustParseDate("2026-01-10")
	cases := []struct {
		name    string
		consent Consent
		asOf    string
		want    bool
	}{
		{"never asked", Consent{}, "2026-02-01", false},
		{"given, on the day itself", Consent{Given: true, GivenOn: given}, "2026-01-10", true},
		{"given, later", Consent{Given: true, GivenOn: given}, "2026-02-01", true},
		{"given, but the day being looked at is before it", Consent{Given: true, GivenOn: given}, "2026-01-09", false},
		{"marked given with no date", Consent{Given: true}, "2026-02-01", false},
		{"withdrawn, on the day itself", Consent{Given: true, GivenOn: given,
			WithdrawnOn: MustParseDate("2026-03-01")}, "2026-03-01", false},
		{"withdrawn, the day before", Consent{Given: true, GivenOn: given,
			WithdrawnOn: MustParseDate("2026-03-01")}, "2026-02-28", true},
		{"withdrawn, afterwards", Consent{Given: true, GivenOn: given,
			WithdrawnOn: MustParseDate("2026-03-01")}, "2026-04-01", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			asOf := MustParseDate(c.asOf)
			if got := c.consent.Active(asOf); got != c.want {
				t.Fatalf("Active(%s) = %v, want %v", asOf, got, c.want)
			}
			why := c.consent.Why(asOf)
			if c.want && why != "" {
				t.Errorf("active consent should give no reason, got %q", why)
			}
			if !c.want && why == "" {
				t.Error("inactive consent must say why, so the pharmacist knows what to fix")
			}
		})
	}
}

// TestConsentWithdrawalReasonOffersErasure: withdrawal is not only a stop. In
// both markets the patient can ask for their record to be erased, so the reason
// shown to the pharmacist points at that rather than only at the stop.
func TestConsentWithdrawalReasonOffersErasure(t *testing.T) {
	c := Consent{Given: true, GivenOn: MustParseDate("2026-01-01"),
		WithdrawnOn: MustParseDate("2026-02-01")}
	why := c.Why(MustParseDate("2026-03-01"))
	if !strings.Contains(why, "erase") {
		t.Errorf("Why = %q, want it to offer erasure", why)
	}
}

func TestConsentAllowsPerChannel(t *testing.T) {
	asOf := MustParseDate("2026-02-01")
	c := Consent{Given: true, GivenOn: MustParseDate("2026-01-01"),
		Channels: []Channel{ChannelCall}}
	if c.Allows(ChannelWhatsApp, asOf) {
		t.Error("agreeing to a phone call is not agreeing to a WhatsApp message")
	}
	if !c.Allows(ChannelCall, asOf) {
		t.Error("the channel the patient agreed to must be allowed")
	}
	// Withdrawal closes every channel at once.
	c.WithdrawnOn = MustParseDate("2026-01-20")
	if c.Allows(ChannelCall, asOf) {
		t.Error("withdrawal closes every channel")
	}
}

func TestConsentValidate(t *testing.T) {
	cases := []struct {
		name    string
		in      Consent
		wantErr bool
	}{
		{"never asked", Consent{}, false},
		{"given with a date", Consent{Given: true, GivenOn: MustParseDate("2026-01-01")}, false},
		{"given with no date", Consent{Given: true}, true},
		{"withdrawn before it was given", Consent{Given: true,
			GivenOn:     MustParseDate("2026-02-01"),
			WithdrawnOn: MustParseDate("2026-01-01")}, true},
		{"withdrawn when it was never given", Consent{WithdrawnOn: MustParseDate("2026-01-01")}, true},
		{"an unknown channel", Consent{Given: true, GivenOn: MustParseDate("2026-01-01"),
			Channels: []Channel{"telegram"}}, true},
		{"an over-long evidence note", Consent{Given: true, GivenOn: MustParseDate("2026-01-01"),
			Evidence: strings.Repeat("x", MaxTextRunes+1)}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.in.Validate()
			if c.wantErr && err == nil {
				t.Fatal("wanted an error")
			}
			if !c.wantErr && err != nil {
				t.Fatalf("returned %v", err)
			}
		})
	}
}

func TestConsentNormalise(t *testing.T) {
	c := Consent{Given: true, GivenOn: MustParseDate("2026-01-01"),
		Channels: []Channel{ChannelWhatsApp, ChannelWhatsApp, ChannelSMS},
		Evidence: "  signed slip in the folder  "}
	got := c.Normalise()
	if len(got.Channels) != 2 {
		t.Errorf("channels = %v, want the duplicate dropped", got.Channels)
	}
	if got.Evidence != "signed slip in the folder" {
		t.Errorf("evidence = %q, want it trimmed", got.Evidence)
	}

	// A consent that was never given keeps no channels and no date, so
	// nothing downstream can read a permission off a record that has none.
	never := Consent{Channels: []Channel{ChannelWhatsApp}, GivenOn: MustParseDate("2026-01-01")}.Normalise()
	if len(never.Channels) != 0 || !never.GivenOn.Zero() {
		t.Errorf("a consent that was not given kept %v / %s", never.Channels, never.GivenOn)
	}
}
