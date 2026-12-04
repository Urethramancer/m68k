package disassembler

import (
	"strconv"
	"strings"
)

// parseAbsoluteAddress tries to find an absolute hex/dec address inside an EA text.
// e.g. "$1234.w", "$001000.l" or "4096" -> returns integer address or -1.
// Absolute short addresses with bit 15 set ($8000.w..$ffff.w) sign-extend to
// high 24-bit space on MC68000 and return -1.
func parseAbsoluteAddress(op string) int {
	if op == "" {
		return -1
	}
	// look for "$", then read contiguous hex digits
	i := strings.Index(op, "$")
	if i >= 0 {
		j := i + 1
		for j < len(op) && isHexDigit(op[j]) {
			j++
		}
		if j > i+1 {
			sub := op[i+1 : j]
			if v, err := strconv.ParseInt(sub, 16, 64); err == nil {
				if strings.HasSuffix(strings.ToLower(op), ".w") && v >= 0x8000 && v <= 0xFFFF {
					return -1
				}
				return int(v)
			}
		}
	}
	// try decimal parse as fallback
	if v, err := strconv.Atoi(strings.Trim(op, " ()")); err == nil {
		return v
	}
	return -1
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
