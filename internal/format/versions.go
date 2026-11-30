package format

import (
	"strconv"
	"strings"
)

// A version range (spec 2.5): one or two comparisons separated by a
// space, each an operator (>=, >, <=, <, =) and a version; "" is any
// version.
type Range []Comparison

// Comparison is one of a range's comparisons.
type Comparison struct {
	Op      string
	Version string
}

// ParseRange reads a version range.
func ParseRange(text string) (Range, error) {
	if text == "" {
		return nil, nil
	}
	fields := strings.Split(text, " ")
	if len(fields) > 2 {
		return nil, invalid("versions", "%q: one or two comparisons (>=1.2 <2)", text)
	}
	var made Range
	for _, field := range fields {
		var op string
		for _, each := range []string{">=", "<=", ">", "<", "="} {
			if strings.HasPrefix(field, each) {
				op = each
				break
			}
		}
		if op == "" {
			return nil, invalid("versions", "%q: each comparison starts with >=, >, <=, < or =", text)
		}
		version := field[len(op):]
		if err := CheckVersion(version); err != nil {
			return nil, invalid("versions", "%q: %v", text, err)
		}
		made = append(made, Comparison{Op: op, Version: version})
	}
	return made, nil
}

// Allows says whether version is in the range.
func (thisRef Range) Allows(version string) bool {
	for _, each := range thisRef {
		c := CompareVersions(version, each.Version)
		ok := false
		switch each.Op {
		case ">=":
			ok = c >= 0
		case ">":
			ok = c > 0
		case "<=":
			ok = c <= 0
		case "<":
			ok = c < 0
		case "=":
			ok = c == 0
		}
		if !ok {
			return false
		}
	}
	return true
}

// String is the range in words: "156.0.28 or later", "any version".
func (thisRef Range) String() string {
	if len(thisRef) == 0 {
		return "any version"
	}
	var parts []string
	for _, each := range thisRef {
		switch each.Op {
		case ">=":
			parts = append(parts, each.Version+" or later")
		case ">":
			parts = append(parts, "later than "+each.Version)
		case "<=":
			parts = append(parts, each.Version+" or earlier")
		case "<":
			parts = append(parts, "earlier than "+each.Version)
		case "=":
			parts = append(parts, each.Version)
		}
	}
	return strings.Join(parts, " and ")
}

// CompareVersions compares two versions part by part between dots:
// numbers as numbers, other parts as text, a missing part as 0; -1, 0
// or 1.
func CompareVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(as), len(bs)); i++ {
		x, y := "0", "0"
		if i < len(as) {
			x = as[i]
		}
		if i < len(bs) {
			y = bs[i]
		}
		xn, xerr := strconv.ParseUint(x, 10, 64)
		yn, yerr := strconv.ParseUint(y, 10, 64)
		switch {
		case xerr == nil && yerr == nil:
			if xn != yn {
				if xn < yn {
					return -1
				}
				return 1
			}
		case xerr == nil: // a number before text
			return -1
		case yerr == nil:
			return 1
		default:
			if c := strings.Compare(x, y); c != 0 {
				return c
			}
		}
	}
	return 0
}
