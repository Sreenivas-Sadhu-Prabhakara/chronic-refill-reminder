package refill

import "testing"

func TestParseQuantity(t *testing.T) {
	cases := []struct {
		in      string
		want    int
		wantErr bool
	}{
		{"", 0, false},
		{"  ", 0, false},
		{"1", 1000, false},
		{"30", 30000, false},
		{"0.5", 500, false},
		{".5", 500, false},
		{"0.25", 250, false},
		{"1.5", 1500, false},
		{"1.25", 1250, false},
		{" 2.5 ", 2500, false},
		// A dose is as often written as a fraction as a decimal.
		{"1/2", 500, false},
		{"1/4", 250, false},
		{"3/4", 750, false},
		{"1/8", 125, false},
		{"1 1/2", 1500, false},
		{"2 1/4", 2250, false},
		{"-1", 0, true},
		{"-0.5", 0, true},
		{"1/0", 0, true},
		{"half", 0, true},
		{"1/2/3", 0, true},
		{"abc", 0, true},
		{"1000000", 0, true},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			got, err := ParseQuantity(c.in)
			if c.wantErr {
				if err == nil {
					t.Fatalf("ParseQuantity(%q) = %d, wanted an error", c.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseQuantity(%q) returned %v", c.in, err)
			}
			if got != c.want {
				t.Fatalf("ParseQuantity(%q) = %d, want %d", c.in, got, c.want)
			}
		})
	}
}

// TestQuantityRoundTrip: a figure the pharmacist typed must come back out the
// same, or the number on the screen stops matching the one in the packet.
func TestQuantityRoundTrip(t *testing.T) {
	for _, raw := range []string{"0", "1", "0.5", "1.5", "2.25", "30", "100", "0.125"} {
		milli, err := ParseQuantity(raw)
		if err != nil {
			t.Fatalf("ParseQuantity(%q): %v", raw, err)
		}
		if got := FormatQuantity(milli); got != raw {
			t.Errorf("%q -> %d -> %q, want it back unchanged", raw, milli, got)
		}
	}
}

func TestParseMoney(t *testing.T) {
	cases := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{"", 0, false},
		{"0", 0, false},
		{"1", 100, false},
		{"120", 12000, false},
		{"120.50", 12050, false},
		{"120.5", 12050, false},
		{"120.05", 12005, false},
		{"1,250.75", 125075, false},
		{"₹340", 34000, false},
		{"₱340.25", 34025, false},
		// The classic float trap: 12.10 as a float times a hundred is
		// 1209.9999999999998. Reading the digits as text cannot do that.
		{"12.10", 1210, false},
		{"0.07", 7, false},
		{"-5", 0, true},
		{"1.234", 0, true},
		{"abc", 0, true},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			got, err := ParseMoney(c.in)
			if c.wantErr {
				if err == nil {
					t.Fatalf("ParseMoney(%q) = %d, wanted an error", c.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMoney(%q) returned %v", c.in, err)
			}
			if got != c.want {
				t.Fatalf("ParseMoney(%q) = %d minor units, want %d", c.in, got, c.want)
			}
		})
	}
}

// TestMoneyNeverDrifts adds a price a thousand times in integer minor units.
// The same loop in rupees as a float64 drifts; this one cannot.
func TestMoneyNeverDrifts(t *testing.T) {
	price, err := ParseMoney("12.10")
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for i := 0; i < 1000; i++ {
		total += price
	}
	if total != 1210000 {
		t.Fatalf("a thousand fills at 12.10 total %s, want 12100.00", FormatMoney(total))
	}
	if FormatMoney(total) != "12100.00" {
		t.Fatalf("FormatMoney = %q, want 12100.00", FormatMoney(total))
	}
}

func TestFormatMoney(t *testing.T) {
	cases := map[int64]string{0: "0.00", 7: "0.07", 70: "0.70", 100: "1.00", 12050: "120.50", -500: "-5.00"}
	for minor, want := range cases {
		if got := FormatMoney(minor); got != want {
			t.Errorf("FormatMoney(%d) = %q, want %q", minor, got, want)
		}
	}
}

func TestMarketsAndUnits(t *testing.T) {
	if got, _ := ParseMarket(""); got != India {
		t.Errorf("an empty market defaults to %q, want IN", got)
	}
	if _, err := ParseMarket("UK"); err == nil {
		t.Error("a market this tool does not cover must be refused, not guessed")
	}
	if India.Currency() != "₹" || Philippines.Currency() != "₱" {
		t.Error("each market prints its own currency symbol")
	}
	if India.MinorName() != "paise" || Philippines.MinorName() != "centavos" {
		t.Error("each market names its own minor unit")
	}
	// Both statutes are named in full and neither is invented.
	if India.PrivacyLaw() != "Digital Personal Data Protection Act, 2023" {
		t.Errorf("India privacy law = %q", India.PrivacyLaw())
	}
	if Philippines.PrivacyLaw() != "Data Privacy Act of 2012 (Republic Act No. 10173)" {
		t.Errorf("Philippines privacy law = %q", Philippines.PrivacyLaw())
	}

	if got, _ := ParseUnit(""); got != UnitTablet {
		t.Errorf("an empty unit defaults to %q, want tablet", got)
	}
	if _, err := ParseUnit("grams"); err == nil {
		t.Error("a unit this tool does not count in must be refused")
	}
	if UnitTablet.Plural(1) != "tablet" || UnitTablet.Plural(2) != "tablets" {
		t.Error("a tablet takes a plural")
	}
	if UnitML.Plural(2) != "ml" {
		t.Error("millilitres do not take a plural")
	}
}
