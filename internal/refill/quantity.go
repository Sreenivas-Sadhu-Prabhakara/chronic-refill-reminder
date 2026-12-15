package refill

import (
	"fmt"
	"strconv"
	"strings"
)

// Unit is what a quantity is counted in. It changes nothing in the arithmetic —
// a quantity and a dose are always in the same unit for one item — but it is
// what makes "30" readable as thirty tablets rather than thirty millilitres.
type Unit string

const (
	UnitTablet  Unit = "tablet"
	UnitCapsule Unit = "capsule"
	UnitML      Unit = "ml"
	UnitDose    Unit = "dose"
	UnitSachet  Unit = "sachet"
	UnitUnit    Unit = "unit"
)

// AllUnits lists the units the interface offers, in the order it offers them.
func AllUnits() []Unit {
	return []Unit{UnitTablet, UnitCapsule, UnitML, UnitDose, UnitSachet, UnitUnit}
}

// ParseUnit reads a unit, defaulting an empty string to tablets because that is
// what the overwhelming majority of maintenance medicine is.
func ParseUnit(raw string) (Unit, error) {
	trimmed := Unit(strings.ToLower(strings.TrimSpace(raw)))
	if trimmed == "" {
		return UnitTablet, nil
	}
	for _, u := range AllUnits() {
		if u == trimmed {
			return u, nil
		}
	}
	return "", fmt.Errorf("%q is not a unit this tool counts in", raw)
}

// Plural names a count of a unit for a message a patient will read. Millilitres
// and doses do not take a plural the way a tablet does.
func (u Unit) Plural(n int) string {
	switch u {
	case UnitML:
		return "ml"
	case UnitTablet, UnitCapsule, UnitDose, UnitSachet, UnitUnit:
		if n == 1 {
			return string(u)
		}
		return string(u) + "s"
	default:
		return string(u)
	}
}

// ParseQuantity reads a quantity or a dose into thousandths of a unit, the
// fixed scale everything in this tool is counted in.
//
// Three forms are accepted, because all three are how a dose is written on a
// label: a decimal ("0.5", "1.25"), a plain fraction ("1/2", "3/4") and a mixed
// number ("1 1/2"). An empty string is nought, not an error, because a form
// field nobody filled in is a missing figure and the caller decides what that
// means.
func ParseQuantity(raw string) (int, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, nil
	}
	// Mixed number: a whole part, a space, then a fraction.
	if whole, frac, found := strings.Cut(text, " "); found {
		w, err := ParseQuantity(strings.TrimSpace(whole))
		if err != nil {
			return 0, fmt.Errorf("%q is not a quantity", raw)
		}
		f, err := ParseQuantity(strings.TrimSpace(frac))
		if err != nil {
			return 0, fmt.Errorf("%q is not a quantity", raw)
		}
		if w < 0 || f < 0 {
			return 0, fmt.Errorf("%q is not a quantity", raw)
		}
		return w + f, nil
	}
	if numerator, denominator, found := strings.Cut(text, "/"); found {
		n, err := strconv.Atoi(strings.TrimSpace(numerator))
		if err != nil {
			return 0, fmt.Errorf("%q is not a quantity", raw)
		}
		d, err := strconv.Atoi(strings.TrimSpace(denominator))
		if err != nil || d == 0 {
			return 0, fmt.Errorf("%q is not a quantity: a fraction needs a denominator", raw)
		}
		if n < 0 || d < 0 {
			return 0, fmt.Errorf("a quantity cannot be negative")
		}
		// Round to nearest thousandth. Only a denominator that does not divide
		// 1000 — a third, a seventh — loses anything here, and no tablet is
		// scored to break into those.
		return (n*MilliPerUnit + d/2) / d, nil
	}

	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a quantity", raw)
	}
	if value < 0 {
		return 0, fmt.Errorf("a quantity cannot be negative")
	}
	// The decimal is read as text and scaled to an integer immediately. No
	// further arithmetic in this tool touches a float, so the familiar
	// 0.1 + 0.2 problem cannot reach a run-out date.
	scaled := value*float64(MilliPerUnit) + 0.5
	if scaled > float64(MaxQuantityMilli) {
		return 0, fmt.Errorf("%q is larger than this tool will record", raw)
	}
	return int(scaled), nil
}

// FormatQuantity renders thousandths of a unit back as a figure a person reads,
// trimming the trailing zeroes so 1000 is "1" and 1500 is "1.5".
func FormatQuantity(milli int) string {
	if milli < 0 {
		return "-" + FormatQuantity(-milli)
	}
	whole := milli / MilliPerUnit
	frac := milli % MilliPerUnit
	if frac == 0 {
		return strconv.Itoa(whole)
	}
	text := fmt.Sprintf("%d.%03d", whole, frac)
	return strings.TrimRight(text, "0")
}

// Market is which of the two countries' rules and currency a patient's record
// is kept under. It decides the currency and which data-protection statute the
// interface names, and nothing else — the arithmetic is identical.
type Market string

const (
	India       Market = "IN"
	Philippines Market = "PH"
)

// AllMarkets lists the markets, in the order the interface offers them.
func AllMarkets() []Market { return []Market{India, Philippines} }

// ParseMarket reads a market, defaulting an empty string to India.
func ParseMarket(raw string) (Market, error) {
	switch Market(strings.ToUpper(strings.TrimSpace(raw))) {
	case India, "":
		return India, nil
	case Philippines:
		return Philippines, nil
	default:
		return "", fmt.Errorf("%q is not a market: use IN or PH", raw)
	}
}

// Label is the market's name for the interface.
func (m Market) Label() string {
	if m == Philippines {
		return "Philippines"
	}
	return "India"
}

// Currency is the symbol money is printed with.
func (m Market) Currency() string {
	if m == Philippines {
		return "₱"
	}
	return "₹"
}

// MinorName is what a hundredth of the currency is called, used in the
// interface so the pharmacist knows what the stored figure is.
func (m Market) MinorName() string {
	if m == Philippines {
		return "centavos"
	}
	return "paise"
}

// PrivacyLaw is the data-protection statute the interface names for a patient
// kept under this market. Both are real and both are named in full.
func (m Market) PrivacyLaw() string {
	if m == Philippines {
		return "Data Privacy Act of 2012 (Republic Act No. 10173)"
	}
	return "Digital Personal Data Protection Act, 2023"
}

// MinorPerMajor is one hundred in both markets: a rupee is a hundred paise and
// a peso is a hundred centavos.
const MinorPerMajor = 100

// ParseMoney reads an amount written in major units into integer minor units —
// paise or centavos. Money never becomes a float anywhere in this tool, so a
// price cannot drift by a fraction of a paisa however many fills a patient has.
//
// It reads the digits as text rather than parsing a float and multiplying,
// because 12.10 parsed as a float and multiplied by a hundred is 1209.9999.
func ParseMoney(raw string) (int64, error) {
	text := strings.TrimSpace(raw)
	text = strings.NewReplacer(",", "", "₹", "", "₱", "", " ", "").Replace(text)
	if text == "" {
		return 0, nil
	}
	if strings.HasPrefix(text, "-") {
		return 0, fmt.Errorf("an amount cannot be negative")
	}
	major, minor, found := strings.Cut(text, ".")
	if major == "" {
		major = "0"
	}
	whole, err := strconv.ParseInt(major, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	var fraction int64
	if found {
		switch len(minor) {
		case 0:
			minor = "00"
		case 1:
			minor += "0"
		case 2:
		default:
			return 0, fmt.Errorf("%q has more than two decimal places; money here is to the paisa or centavo", raw)
		}
		fraction, err = strconv.ParseInt(minor, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%q is not an amount", raw)
		}
	}
	if whole > MaxAmountMinor/MinorPerMajor {
		return 0, fmt.Errorf("%q is larger than this tool will record", raw)
	}
	return whole*MinorPerMajor + fraction, nil
}

// FormatMoney renders integer minor units as major units with two decimal
// places and no currency symbol, so the caller chooses the symbol.
func FormatMoney(minor int64) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	return fmt.Sprintf("%s%d.%02d", sign, minor/MinorPerMajor, minor%MinorPerMajor)
}
