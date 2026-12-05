package disassembler

import (
	"fmt"
	"strings"
)

// analyzeAndFormatData emits a data region. Runs of zero bytes are collapsed
// into ds.l, ds.w or ds.b directives; non-zero bytes are emitted as dc.b hex.
func analyzeAndFormatData(data []byte) string {
	if len(data) == 0 {
		return ""
	}

	var sb strings.Builder
	i := 0
	for i < len(data) {
		// Count consecutive zero bytes starting at i.
		zeroStart := i
		for i < len(data) && data[i] == 0 {
			i++
		}
		zeroLen := i - zeroStart
		if zeroLen > 0 {
			// Only emit ds.* for runs of 4+ zeros or trailing zeros;
			// short leading zero runs (e.g. 1 byte before odd non-zero bytes)
			// stay in the dc.b chunk so asm68's even-padding does not shift layout.
			if zeroLen >= 4 || i == len(data) {
				sb.WriteString(formatZeroRun(zeroLen))
				continue
			}
			i = zeroStart
		}

		// Count consecutive non-zero (or mixed) bytes until the next
		// zero run worth collapsing (4+ zeros).
		nonZeroStart := i
		for i < len(data) {
			// Look ahead for a collapsible zero run.
			if data[i] == 0 {
				j := i
				for j < len(data) && data[j] == 0 {
					j++
				}
				if j-i >= 4 {
					// Keep the preceding non-zero chunk even-sized so asm68's
					// automatic dc.b even-padding doesn't insert an extra byte.
					if (i-nonZeroStart)%2 != 0 {
						i++
					}
					break // Let the zero-run handler pick this up.
				}
				i = j // Short zero run — include in non-zero chunk.
			} else {
				i++
			}
		}
		sb.WriteString(formatHexBytes(data[nonZeroStart:i]))
	}
	return sb.String()
}

// formatZeroRun emits the most compact ds.X directive for a run of n zero
// bytes. Prefers ds.l when longword-aligned, then ds.w, then ds.b.
func formatZeroRun(n int) string {
	if n == 0 {
		return ""
	}
	var sb strings.Builder
	if n >= 4 {
		longs := n / 4
		fmt.Fprintf(&sb, "    ds.l    %d\n", longs)
		n -= longs * 4
	}
	if n >= 2 {
		words := n / 2
		fmt.Fprintf(&sb, "    ds.w    %d\n", words)
		n -= words * 2
	}
	if n > 0 {
		fmt.Fprintf(&sb, "    ds.b    %d\n", n)
	}
	return sb.String()
}

// formatHexBytes formats a slice of bytes into dc.b directives, 16 bytes per
// line. Each line is guaranteed to contain an even number of bytes so that the
// assembler's automatic dc.b even-padding doesn't insert unwanted zeros.
func formatHexBytes(data []byte) string {
	if len(data) == 0 {
		return ""
	}

	const bytesPerLine = 16
	var sb strings.Builder

	// Fast path: total byte count is even — every 16-byte chunk is even and
	// the last chunk (≤16 bytes) is also even.
	if len(data)%2 == 0 {
		for i := 0; i < len(data); i += bytesPerLine {
			end := i + bytesPerLine
			if end > len(data) {
				end = len(data)
			}
			writeHexLine(&sb, data[i:end])
		}
		return sb.String()
	}

	// Odd total: emit full 16-byte lines, then emit the remaining odd tail.
	i := 0
	remaining := len(data)
	for remaining > bytesPerLine {
		writeHexLine(&sb, data[i:i+bytesPerLine])
		i += bytesPerLine
		remaining -= bytesPerLine
	}
	if remaining > 0 {
		writeHexLine(&sb, data[i:i+remaining])
	}

	return sb.String()
}

// writeHexLine writes a single "    dc.b    $NN,$NN,...\n" line.
func writeHexLine(sb *strings.Builder, chunk []byte) {
	sb.WriteString("    dc.b    ")
	for j, b := range chunk {
		if j > 0 {
			sb.WriteByte(',')
		}
		fmt.Fprintf(sb, "$%02x", b)
	}
	sb.WriteByte('\n')
}
