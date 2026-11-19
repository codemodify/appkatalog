// Package size writes sizes as every appkatalog UI does (the owner, M2):
// powers of 1000, "3 MB", "8.1 MB", "1.4 GB", "310 MB", one decimal under
// 10; the page's web/src/words.ts writes them the same way.
package size

import (
	"fmt"
	"strconv"
	"strings"
)

// Unit is the unit a size is written in, and its size.
func Unit(bytes int64) (float64, string) {
	switch {
	case bytes >= 1e9:
		return 1e9, "GB"
	case bytes >= 1e6:
		return 1e6, "MB"
	case bytes >= 1e3:
		return 1e3, "KB"
	}
	return 1, "bytes"
}

// Number is a value with one decimal under 10 ("8.1", "3"), none from 10.
func Number(value float64) string {
	if value >= 10 {
		return strconv.FormatFloat(value, 'f', 0, 64)
	}
	return strings.TrimSuffix(strconv.FormatFloat(value, 'f', 1, 64), ".0")
}

// Text is a size: "3 MB", "512 bytes".
func Text(bytes int64) string {
	value, unit := Unit(bytes)
	if unit == "bytes" {
		return strconv.FormatInt(bytes, 10) + " bytes"
	}
	return Number(float64(bytes)/value) + " " + unit
}

// Of is "8.1 of 24 MB": done in the total's unit.
func Of(done, total int64) string {
	value, unit := Unit(total)
	if unit == "bytes" {
		return fmt.Sprintf("%d of %d bytes", done, total)
	}
	return Number(float64(done)/value) + " of " + Number(float64(total)/value) + " " + unit
}
