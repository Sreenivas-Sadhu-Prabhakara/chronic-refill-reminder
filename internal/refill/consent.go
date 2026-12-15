package refill

import (
	"fmt"
	"strings"
)

// Channel is how a patient agreed to be contacted. A patient who said yes to a
// phone call has not said yes to a WhatsApp message, so the channels are
// recorded separately and the tool will only prepare a message for a channel
// the patient actually agreed to.
type Channel string

const (
	ChannelWhatsApp Channel = "whatsapp"
	ChannelSMS      Channel = "sms"
	ChannelCall     Channel = "call"
	ChannelInPerson Channel = "inPerson"
)

// AllChannels lists the channels in the order the interface offers them.
func AllChannels() []Channel {
	return []Channel{ChannelWhatsApp, ChannelSMS, ChannelCall, ChannelInPerson}
}

// Label is the channel in words.
func (c Channel) Label() string {
	switch c {
	case ChannelWhatsApp:
		return "WhatsApp"
	case ChannelSMS:
		return "SMS"
	case ChannelCall:
		return "phone call"
	case ChannelInPerson:
		return "mention it when they next come in"
	default:
		return string(c)
	}
}

// ParseChannel reads a channel.
func ParseChannel(raw string) (Channel, error) {
	trimmed := Channel(strings.TrimSpace(raw))
	for _, c := range AllChannels() {
		if c == trimmed {
			return c, nil
		}
	}
	return "", fmt.Errorf("%q is not a contact channel", raw)
}

// Consent is the patient's own permission to be reminded, and the pharmacy's
// record of it.
//
// This is not a formality bolted on the side. A pharmacy's record of who takes
// what is health data about an identified person in both of this tool's
// markets, and a refill reminder is the pharmacy using it to contact them.
// Under the Digital Personal Data Protection Act, 2023 in India and the Data
// Privacy Act of 2012 (Republic Act No. 10173) in the Philippines, the patient
// is entitled to be told what is being done with their data, to agree to it,
// and to change their mind. This tool therefore refuses to prepare a reminder
// for a patient whose consent is not recorded as given and not withdrawn, and
// says which it is.
//
// The wording of the consent itself is the pharmacy's own: the Evidence field
// holds a note of how it was taken, not a form of words supplied by this tool.
// This tool does not draft consent language, because the words that satisfy a
// statute are not something a tool can hand out.
type Consent struct {
	// Given records that the patient agreed to be contacted about refills.
	Given bool `json:"given"`
	// GivenOn is the day they agreed.
	GivenOn Date `json:"givenOn"`
	// Channels are the ways they agreed to be contacted.
	Channels []Channel `json:"channels"`
	// Evidence is the pharmacy's own note of how consent was taken and where
	// the record of it is kept — "signed slip in the consent folder", "said
	// yes at the counter, initialled on the bill copy".
	Evidence string `json:"evidence,omitempty"`
	// WithdrawnOn is the day the patient asked to stop. From that day the tool
	// prepares nothing for them, and the pharmacist is shown the option to
	// erase their record outright.
	WithdrawnOn Date `json:"withdrawnOn"`
	// NoticeGivenOn is the day the patient was told what the pharmacy keeps
	// and why — the notice that goes with consent in both markets. It is
	// recorded separately because consent without notice is not consent.
	NoticeGivenOn Date `json:"noticeGivenOn"`
}

// Active reports whether a reminder may be prepared for this patient on a day.
func (c Consent) Active(asOf Date) bool {
	if !c.Given || c.GivenOn.Zero() {
		return false
	}
	if asOf.Before(c.GivenOn) {
		return false
	}
	if !c.WithdrawnOn.Zero() && !asOf.Before(c.WithdrawnOn) {
		return false
	}
	return true
}

// Why says, in words the pharmacist can act on, why no reminder will be
// prepared. It returns an empty string when consent is active.
func (c Consent) Why(asOf Date) string {
	switch {
	case !c.Given:
		return "no consent recorded — ask the patient before contacting them about refills"
	case c.GivenOn.Zero():
		return "consent is marked as given but no date was recorded"
	case asOf.Before(c.GivenOn):
		return fmt.Sprintf("consent starts on %s, after the day being looked at", c.GivenOn)
	case !c.WithdrawnOn.Zero() && !asOf.Before(c.WithdrawnOn):
		return fmt.Sprintf("consent was withdrawn on %s — prepare nothing, and offer to erase the record", c.WithdrawnOn)
	default:
		return ""
	}
}

// Allows reports whether consent covers one channel. A patient who agreed only
// to a phone call gets no message prepared, and the worklist says to ring them.
func (c Consent) Allows(channel Channel, asOf Date) bool {
	if !c.Active(asOf) {
		return false
	}
	for _, allowed := range c.Channels {
		if allowed == channel {
			return true
		}
	}
	return false
}

// Validate checks the consent record is internally consistent.
func (c Consent) Validate() error {
	if err := textLimit("consent evidence note", c.Evidence); err != nil {
		return err
	}
	for _, channel := range c.Channels {
		if _, err := ParseChannel(string(channel)); err != nil {
			return err
		}
	}
	if c.Given && c.GivenOn.Zero() {
		return fmt.Errorf("consent marked as given needs the date it was given on")
	}
	if !c.WithdrawnOn.Zero() && !c.GivenOn.Zero() && c.WithdrawnOn.Before(c.GivenOn) {
		return fmt.Errorf("consent cannot be withdrawn on %s, before it was given on %s", c.WithdrawnOn, c.GivenOn)
	}
	if !c.Given && !c.WithdrawnOn.Zero() {
		return fmt.Errorf("consent cannot be withdrawn when it was never recorded as given")
	}
	return nil
}

// Normalise trims the note and drops duplicate channels, keeping the order the
// pharmacist chose them in.
func (c Consent) Normalise() Consent {
	c.Evidence = strings.TrimSpace(c.Evidence)
	seen := map[Channel]bool{}
	kept := make([]Channel, 0, len(c.Channels))
	for _, channel := range c.Channels {
		if seen[channel] {
			continue
		}
		seen[channel] = true
		kept = append(kept, channel)
	}
	c.Channels = kept
	if !c.Given {
		// Nothing downstream should ever read a channel list or a date off a
		// consent that was not given.
		c.Channels = []Channel{}
		c.GivenOn = Date{}
	}
	return c
}
