package howen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The JSON this protocol carries does not keep to one shape for a number. The document's
// own samples quote every value, including the ones its tables call numbers — "err":"0",
// "ch":"1", "fs":"102400" — and write a bitmask as "ct":"0x0F", while firmware has been
// seen to send the same fields bare. Fields a table marks mandatory are missing from the
// sample printed beside it, and one field holds a disk name in one message and a small
// number in another. Decoding that with Go's own int would fail on live traffic.
//
// The scalars below are the answer: each accepts quoted and bare, decimal and
// hexadecimal, treats an empty string and null as zero, and marshals to the quoted form
// every device is known to accept. Use them for protocol fields; use Go's own types for
// anything this library computes.

// unquote strips one layer of JSON string quoting, leaving a bare token alone. Escapes
// are JSON's, not Go's: a Windows path arrives with doubled backslashes and a Unix one
// may arrive with every slash escaped. A token without a backslash is copied once rather
// than decoded, so a long value costs its own size and no more.
func unquote(b []byte) (string, error) {
	t := bytes.TrimSpace(b)
	if len(t) < 2 || t[0] != '"' || t[len(t)-1] != '"' {
		return string(t), nil
	}
	if bytes.IndexByte(t, '\\') < 0 {
		return strings.TrimSpace(string(t[1 : len(t)-1])), nil
	}
	var v string
	if err := json.Unmarshal(t, &v); err != nil {
		return "", fmt.Errorf("howen: malformed JSON string %s: %w", truncate(string(t)), err)
	}
	return strings.TrimSpace(v), nil
}

// numeric splits a token into the digits to parse, their base and a sign, and reports
// whether there is anything to parse at all. An empty string and null are not errors:
// the protocol writes an empty value where a field does not apply. The base is sixteen
// only behind an 0x prefix — a bare "0F" is left to fail rather than guessed at, because
// guessing would read a decimal 10 as 16.
func numeric(b []byte) (digits string, base int, negative, present bool, err error) {
	s, err := unquote(b)
	if err != nil {
		return "", 0, false, false, err
	}
	if s == "" || s == "null" {
		return "", 0, false, false, nil
	}
	switch s[0] {
	case '-':
		negative, s = true, s[1:]
	case '+':
		s = s[1:]
	}
	base = 10
	if len(s) > 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		s, base = s[2:], 16
	}
	// ParseInt takes a sign of its own, so "--5" and "0x-5" would reach it as "-5".
	if s != "" && (s[0] == '-' || s[0] == '+') {
		return "", 0, false, false, fmt.Errorf("howen: %q is not a number: second sign", b)
	}
	return s, base, negative, true, nil
}

// parseInt reads an integer field in any of the forms the protocol writes one.
func parseInt(b []byte) (int64, error) {
	digits, base, negative, present, err := numeric(b)
	if err != nil || !present {
		return 0, err
	}
	// The sign goes back in before parsing, so the most negative int64 stays in range.
	if negative {
		digits = "-" + digits
	}
	v, err := strconv.ParseInt(digits, base, 64)
	if err != nil {
		return 0, fmt.Errorf("howen: %s is not a number: %w", b, err)
	}
	return v, nil
}

func parseUint(b []byte, bits int) (uint64, error) {
	v, err := parseInt(b)
	if err != nil {
		return 0, err
	}
	if v < 0 {
		return 0, fmt.Errorf("howen: %s is negative where a count was expected", b)
	}
	if bits < 64 && v >= 1<<bits {
		return 0, fmt.Errorf("howen: %s does not fit in %d bits", b, bits)
	}
	return uint64(v), nil
}

// jsonUint decodes a tolerant unsigned field into any of the small protocol enums, so
// each of them needs one line rather than its own parser.
func jsonUint[T ~uint8 | ~uint16 | ~uint32 | ~uint64](b []byte, bits int, dst *T) error {
	v, err := parseUint(b, bits)
	if err != nil {
		return err
	}
	*dst = T(v)
	return nil
}

// quoteDecimal and quoteHex write the two forms the devices send back.
func quoteDecimal(v int64) []byte { return []byte(`"` + strconv.FormatInt(v, 10) + `"`) }
func quoteHex(v uint64, w int) []byte {
	return []byte(fmt.Sprintf(`"0x%0*x"`, w, v))
}

// An Int64 is an integer protocol field: quoted or bare, decimal or hexadecimal on the
// way in, quoted decimal on the way out. Where the absence of a field means something —
// most of an alarm's detail object — use a *Int64, which stays nil when the field is not
// there.
type Int64 int64

// UnmarshalJSON accepts every form the protocol writes an integer in.
func (v *Int64) UnmarshalJSON(b []byte) error {
	n, err := parseInt(b)
	if err != nil {
		return err
	}
	*v = Int64(n)
	return nil
}

// MarshalJSON writes the quoted decimal form.
func (v Int64) MarshalJSON() ([]byte, error) { return quoteDecimal(int64(v)), nil }

// String prints the number.
func (v Int64) String() string { return strconv.FormatInt(int64(v), 10) }

// A Float64 is a measured protocol field — a temperature, a fuel level, a threshold.
// The document gives no precision for any of them, so nothing here scales the value.
type Float64 float64

// UnmarshalJSON accepts a quoted or bare number.
func (v *Float64) UnmarshalJSON(b []byte) error {
	s, err := unquote(b)
	if err != nil {
		return err
	}
	if s == "" || s == "null" {
		*v = 0
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("howen: %s is not a number: %w", b, err)
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return fmt.Errorf("howen: %s is not a finite number", b)
	}
	*v = Float64(f)
	return nil
}

// MarshalJSON writes the quoted form, with no trailing zeroes.
func (v Float64) MarshalJSON() ([]byte, error) {
	return []byte(`"` + strconv.FormatFloat(float64(v), 'f', -1, 64) + `"`), nil
}

// String prints the number.
func (v Float64) String() string { return strconv.FormatFloat(float64(v), 'f', -1, 64) }

// A String is a text protocol field that sometimes arrives as a number. The alarm detail
// field num is the reason: it is a disk name such as "sd1" for a storage alarm and a door
// number for a door alarm, and the same Go field has to hold both.
type String string

// UnmarshalJSON accepts a string or a bare number.
func (v *String) UnmarshalJSON(b []byte) error {
	s, err := unquote(b)
	if err != nil {
		return err
	}
	if s == "null" {
		s = ""
	}
	*v = String(s)
	return nil
}

// MarshalJSON writes the quoted string.
func (v String) MarshalJSON() ([]byte, error) { return json.Marshal(string(v)) }

// String returns the text.
func (v String) String() string { return string(v) }

// UnmarshalJSON accepts the subscription mask in any of its written forms: "0x0F", 15 or
// "15". The document's own example is the first.
func (c *Content) UnmarshalJSON(b []byte) error { return jsonUint(b, 16, c) }

// MarshalJSON writes the mask as the document writes it, hexadecimal and quoted.
func (c Content) MarshalJSON() ([]byte, error) { return quoteHex(uint64(c), 4), nil }
