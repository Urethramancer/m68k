package assembler

import (
	"fmt"
	"strings"
)

// getDirectiveSize calculates the byte size of a directive for the sizing pass.
//
// Note: pc is passed so .even can be sized correctly.
func (asm *assembler) getDirectiveSize(n *Node, pc uint32) (uint32, error) {
	// normalize directive: lowercase, drop an optional leading dot
	raw := strings.ToLower(n.Parts[0])
	dir := strings.TrimPrefix(raw, ".")

	switch dir {
	case "even":
		// if current pc is odd, .even emits one padding byte
		if pc%2 != 0 {
			return 1, nil
		}
		return 0, nil

	case "dc.b", "dc.w", "dc.l":
		if len(n.Parts) < 2 {
			return 0, fmt.Errorf("%s requires at least one value", n.Parts[0])
		}
		values := strings.Join(n.Parts[1:], " ")
		return asm.calculateDcSize(dir, values)

	case "ds.b", "ds.w", "ds.l":
		if len(n.Parts) != 2 {
			return 0, fmt.Errorf("%s requires a single count argument", n.Parts[0])
		}
		count, err := asm.parseConstant(n.Parts[1])
		if err != nil {
			return 0, fmt.Errorf("invalid count for %s: %v", n.Parts[0], err)
		}
		if count < 0 {
			return 0, fmt.Errorf("negative count for %s: %d", n.Parts[0], count)
		}
		elementSize := getElementSize(dir)
		total := uint64(count) * uint64(elementSize)
		if total > 0xFFFFFFFF {
			return 0, fmt.Errorf("size overflow for %s: %d", n.Parts[0], count)
		}
		return uint32(total), nil

	default:
		return 0, fmt.Errorf("unknown directive: %s", n.Parts[0])
	}
}

// generateDirectiveCode generates the binary data for assembler directives.
// Returns a byte slice, as directives like DC.B are not always word-aligned.
func (asm *assembler) generateDirectiveCode(n *Node) ([]byte, error) {
	// Normalize directive name once: lowercase, no leading dot.
	raw := strings.ToLower(n.Parts[0])
	dir := strings.TrimPrefix(raw, ".")

	switch dir {
	case "dc.b", "dc.w", "dc.l":
		if len(n.Parts) < 2 {
			return nil, fmt.Errorf("%s requires at least one value", n.Parts[0])
		}
		values := strings.Join(n.Parts[1:], " ")
		// pass the normalized directive (e.g. "dc.b") and the assembler for symbols.
		return asm.assembleDc(dir, values)

	case "ds.b", "ds.w", "ds.l":
		if len(n.Parts) != 2 {
			return nil, fmt.Errorf("%s requires a single count argument", n.Parts[0])
		}
		count, err := asm.parseConstant(n.Parts[1])
		if err != nil {
			return nil, fmt.Errorf("invalid count for %s: %v", n.Parts[0], err)
		}
		if count < 0 {
			return nil, fmt.Errorf("negative count for %s: %d", n.Parts[0], count)
		}
		elementSize := getElementSize(dir)
		total := uint64(count) * uint64(elementSize)
		if total > 0xFFFFFFFF {
			return nil, fmt.Errorf("size overflow for %s: %d", n.Parts[0], count)
		}
		return make([]byte, uint32(total)), nil

	default:
		return nil, fmt.Errorf("unknown directive: %s", n.Parts[0])
	}
}

// calculateDcSize determines the byte size of a .dc directive's data.
func (asm *assembler) calculateDcSize(directive, values string) (uint32, error) {
	elementSize := getElementSize(directive)
	var size uint32

	tokens, err := splitDcValues(values)
	if err != nil {
		return 0, err
	}
	for _, tok := range tokens {
		if tok.Quoted {
			n := uint32(len(tok.Value))
			if elementSize > 1 {
				if n == 0 {
					n = elementSize
				} else if rem := n % elementSize; rem != 0 {
					n += elementSize - rem
				}
			}
			size += n
		} else {
			// It's a numeric value. It contributes `elementSize` bytes.
			size += elementSize
		}
	}

	// For byte-sized DC directives, many assemblers pad to an even length
	// so that subsequent words/longs remain aligned. Preserve that behaviour
	// to match the test expectations: if elementSize == 1 and size is odd,
	// add one padding byte.
	if elementSize == 1 && size%2 == 1 {
		size++
	}

	return size, nil
}

// assembleDc generates machine data for DC.B/DC.W/DC.L.
func (asm *assembler) assembleDc(directive, values string) ([]byte, error) {
	elementSize := int(getElementSize(directive))
	var bytesBuf []byte

	tokens, err := splitDcValues(values)
	if err != nil {
		return nil, err
	}
	for _, tok := range tokens {
		if tok.Quoted {
			raw := []byte(tok.Value)
			if elementSize > 1 && len(raw) == 1 {
				// Single character literal in dc.w/dc.l is big-endian zero-extended.
				for i := 0; i < elementSize-1; i++ {
					bytesBuf = append(bytesBuf, 0x00)
				}
				bytesBuf = append(bytesBuf, raw[0])
				continue
			}
			bytesBuf = append(bytesBuf, raw...)
			if elementSize > 1 {
				if len(raw) == 0 {
					for i := 0; i < elementSize; i++ {
						bytesBuf = append(bytesBuf, 0x00)
					}
				} else if rem := len(raw) % elementSize; rem != 0 {
					for i := 0; i < elementSize-rem; i++ {
						bytesBuf = append(bytesBuf, 0x00)
					}
				}
			}
			continue
		}

		val, err := asm.parseConstant(tok.Value)
		if err != nil {
			if target, ok := asm.labels[strings.ToLower(tok.Value)]; ok {
				val = int64(target)
			} else {
				return nil, fmt.Errorf("invalid constant '%s': %v", tok.Value, err)
			}
		}

		switch elementSize {
		case 1:
			bytesBuf = append(bytesBuf, byte(val))
		case 2:
			bytesBuf = append(bytesBuf, byte(val>>8), byte(val))
		case 4:
			bytesBuf = append(bytesBuf,
				byte(val>>24), byte(val>>16),
				byte(val>>8), byte(val))
		}
	}

	// For DC.B, pad to an even byte count so subsequent word/long directives
	// remain aligned. This mirrors common assembler behaviour and the test
	// expectations.
	if elementSize == 1 && len(bytesBuf)%2 == 1 {
		bytesBuf = append(bytesBuf, 0x00)
	}

	return bytesBuf, nil
}

// splitDcValues handles mixed quoted strings and numbers correctly.
type dcToken struct {
	Value  string
	Quoted bool
}

func splitDcValues(s string) ([]dcToken, error) {
	var tokens []dcToken
	inQuote := false
	escaped := false
	var quoteChar rune
	var cur strings.Builder
	for _, c := range s {
		if inQuote {
			if escaped {
				switch c {
				case 'n':
					cur.WriteByte('\n')
				case 'r':
					cur.WriteByte('\r')
				case 't':
					cur.WriteByte('\t')
				case '0':
					cur.WriteByte(0)
				case '\\', '\'', '"':
					cur.WriteRune(c)
				default:
					cur.WriteByte('\\')
					cur.WriteRune(c)
				}
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == quoteChar {
				tokens = append(tokens, dcToken{Value: cur.String(), Quoted: true})
				cur.Reset()
				inQuote = false
				continue
			}
			cur.WriteRune(c)
			continue
		}
		switch c {
		case '\'', '"':
			inQuote = true
			quoteChar = c
		case ',':
			if val := strings.TrimSpace(cur.String()); val != "" {
				tokens = append(tokens, dcToken{Value: val})
			}
			cur.Reset()
		default:
			cur.WriteRune(c)
		}
	}
	if inQuote || escaped {
		return nil, fmt.Errorf("unterminated string literal in dc directive")
	}
	if val := strings.TrimSpace(cur.String()); val != "" {
		tokens = append(tokens, dcToken{Value: val})
	}
	return tokens, nil
}

// getElementSize returns element size in bytes for data-storage directives.
func getElementSize(directive string) uint32 {
	// directive is normalized without leading dot (e.g. "dc.b")
	switch strings.ToLower(strings.TrimPrefix(directive, ".")) {
	case "dc.b", "ds.b":
		return 1
	case "dc.w", "ds.w":
		return 2
	case "dc.l", "ds.l":
		return 4
	default:
		return 1
	}
}
