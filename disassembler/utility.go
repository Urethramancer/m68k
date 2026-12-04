package disassembler

import (
	"encoding/binary"
	"fmt"
	"regexp"
	"strings"
)

// SizeSuffix returns the canonical size suffix (.b, .w, .l).
func SizeSuffix(bits uint16) string {
	switch bits {
	case 0:
		return ".b"
	case 1:
		return ".w"
	case 2:
		return ".l"
	default:
		return ""
	}
}

// movemMaskToList converts a register mask into a canonical, human-readable string list (e.g., "d0-d3/a0/a6").
func movemMaskToList(mask uint16) string {
	dRegs := make([]int, 0, 8)
	aRegs := make([]int, 0, 8)

	// The mask is always encoded in the same canonical order:
	// Bits 0-7 -> D0-D7
	// Bits 8-15 -> A0-A7
	for i := 0; i < 8; i++ {
		if (mask & (1 << i)) != 0 {
			dRegs = append(dRegs, i)
		}
		if (mask & (1 << (i + 8))) != 0 {
			aRegs = append(aRegs, i)
		}
	}

	var parts []string
	if len(dRegs) > 0 {
		parts = append(parts, formatRegRange("d", dRegs)...)
	}
	if len(aRegs) > 0 {
		parts = append(parts, formatRegRange("a", aRegs)...)
	}

	return strings.Join(parts, "/")
}

// formatRegRange is a helper to turn a list of register numbers into ranges.
func formatRegRange(prefix string, regs []int) []string {
	if len(regs) == 0 {
		return nil
	}
	var parts []string
	start, end := regs[0], regs[0]

	for i := 1; i < len(regs); i++ {
		if regs[i] == end+1 {
			end = regs[i]
		} else {
			if start == end {
				parts = append(parts, fmt.Sprintf("%s%d", prefix, start))
			} else {
				parts = append(parts, fmt.Sprintf("%s%d-%s%d", prefix, start, prefix, end))
			}
			start, end = regs[i], regs[i]
		}
	}
	if start == end {
		parts = append(parts, fmt.Sprintf("%s%d", prefix, start))
	} else {
		parts = append(parts, fmt.Sprintf("%s%d-%s%d", prefix, start, prefix, end))
	}
	return parts
}

// isValidEA reports whether a 6-bit MC68000 EA field encodes a valid addressing mode.
func isValidEA(ea uint16) bool {
	mode := (ea >> 3) & 7
	reg := ea & 7
	return mode != 7 || reg <= 4
}

// isDataEA reports whether ea is a valid MC68000 data addressing mode (not An).
func isDataEA(ea uint16) bool {
	return isValidEA(ea) && ((ea>>3)&7) != 1
}

// isAlterableEA reports whether ea is an alterable addressing mode on MC68000.
func isAlterableEA(ea uint16) bool {
	mode := (ea >> 3) & 7
	reg := ea & 7
	return mode <= 6 || (mode == 7 && reg <= 1)
}

// isDataAlterableEA reports whether ea is a data alterable addressing mode on MC68000.
func isDataAlterableEA(ea uint16) bool {
	return ((ea>>3)&7) != 1 && isAlterableEA(ea)
}

// isMemoryAlterableEA reports whether ea is a memory alterable addressing mode on MC68000.
func isMemoryAlterableEA(ea uint16) bool {
	mode := (ea >> 3) & 7
	return mode >= 2 && isAlterableEA(ea)
}

// isControlEA reports whether ea is a control addressing mode on MC68000.
func isControlEA(ea uint16) bool {
	mode := (ea >> 3) & 7
	reg := ea & 7
	return mode == 2 || mode == 5 || mode == 6 || (mode == 7 && reg <= 3)
}

// isMovemStoreEA reports whether ea is valid for MOVEM <reglist>,<ea> (control alterable or -(An)).
func isMovemStoreEA(ea uint16) bool {
	mode := (ea >> 3) & 7
	reg := ea & 7
	return mode == 2 || mode == 4 || mode == 5 || mode == 6 || (mode == 7 && reg <= 1)
}

// isMovemLoadEA reports whether ea is valid for MOVEM <ea>,<reglist> (control or (An)+).
func isMovemLoadEA(ea uint16) bool {
	mode := (ea >> 3) & 7
	return mode == 3 || isControlEA(ea)
}

// DecodeEA decodes the effective address field.
func DecodeEA(ea uint16, pc int, code []byte, size uint16) (string, int) {
	if pc < 0 {
		return "?", 0
	}
	mode := (ea >> 3) & 7
	reg := ea & 7

	switch mode {
	case 0:
		return fmt.Sprintf("d%d", reg), 0
	case 1:
		return fmt.Sprintf("a%d", reg), 0
	case 2:
		return fmt.Sprintf("(a%d)", reg), 0
	case 3:
		return fmt.Sprintf("(a%d)+", reg), 0
	case 4:
		return fmt.Sprintf("-(a%d)", reg), 0
	case 5:
		if pc+2 > len(code) {
			return fmt.Sprintf("?,a%d", reg), 0
		}
		disp := int16(binary.BigEndian.Uint16(code[pc:]))
		return fmt.Sprintf("%s(a%d)", formatDisp16(disp), reg), 2
	case 6:
		if pc+2 > len(code) {
			return fmt.Sprintf("?,a%d,x?", reg), 0
		}
		ext := binary.BigEndian.Uint16(code[pc:])
		disp := int8(ext & 0xFF)
		idx := (ext >> 12) & 7
		sizeChar := "w"
		if (ext & 0x0800) != 0 {
			sizeChar = "l"
		}
		regType := "d"
		if (ext & 0x8000) != 0 {
			regType = "a"
		}
		return fmt.Sprintf("%s(a%d,%s%d.%s)", formatDisp8(disp), reg, regType, idx, sizeChar), 2
	case 7:
		switch reg {
		case 0:
			if pc+2 > len(code) {
				return "(?.w)", 0
			}
			addr := binary.BigEndian.Uint16(code[pc:])
			return fmt.Sprintf("$%x.w", addr), 2
		case 1:
			if pc+4 > len(code) {
				return "(?.l)", 0
			}
			addr := binary.BigEndian.Uint32(code[pc:])
			return fmt.Sprintf("$%x.l", addr), 4
		case 2:
			if pc+2 > len(code) {
				return "(?,pc)", 0
			}
			disp := int16(binary.BigEndian.Uint16(code[pc:]))
			return fmt.Sprintf("(%s,pc)", formatDisp16(disp)), 2
		case 3:
			if pc+2 > len(code) {
				return "?,pc,xn", 0
			}
			ext := binary.BigEndian.Uint16(code[pc:])
			disp := int8(ext & 0xFF)
			idx := (ext >> 12) & 7
			sizeChar := "w"
			if (ext & 0x0800) != 0 {
				sizeChar = "l"
			}
			regType := "d"
			if (ext & 0x8000) != 0 {
				regType = "a"
			}
			return fmt.Sprintf("%s(pc,%s%d.%s)", formatDisp8(disp), regType, idx, sizeChar), 2
		case 4:
			return readImmediateBySize(code, pc, size)
		}
	}
	return fmt.Sprintf("(ea mode=%d reg=%d)", mode, reg), 0
}

// readImmediateBySize reads immediate data based on the size field.
func readImmediateBySize(code []byte, pc int, size uint16) (string, int) {
	n := len(code)
	switch size {
	case 0:
		if pc+2 > n {
			return "#<trunc>", 0
		}
		val := int8(code[pc+1])
		return fmt.Sprintf("#%d", val), 2
	case 1:
		if pc+2 > n {
			return "#<trunc>", 0
		}
		w := int16(binary.BigEndian.Uint16(code[pc:]))
		if w >= 0 && w <= 255 {
			return fmt.Sprintf("#%d", w), 2
		}
		return fmt.Sprintf("#$%x", uint16(w)), 2
	case 2:
		if pc+4 > n {
			return "#<trunc>", 0
		}
		l := binary.BigEndian.Uint32(code[pc:])
		return fmt.Sprintf("#$%x", l), 4
	}
	return "#?", 0
}

// Decode decodes a single MC68000 opcode word and returns the mnemonic,
// operand string, and the number of extension bytes consumed. The code slice
// should contain any bytes following the opcode word.
func Decode(op uint16, pc int, code []byte) (string, string, int) {
	if pc < 0 {
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}
	return decode(op, pc, code)
}

func formatDisp8(v int8) string {
	// Always use signed decimal for displacements; assembler.parse handles
	// decimal forms and tests expect decimal in many places (movep, etc.).
	return fmt.Sprintf("%d", v)
}

func formatDisp16(v int16) string {
	// Prefer signed decimal for consistency with test expectations.
	return fmt.Sprintf("%d", v)
}

func formatDisp(v int64) string {
	if v >= 0 {
		return fmt.Sprintf("+%d", v)
	}
	return fmt.Sprintf("%d", v)
}

// labelName generates a label string based on the address and its context.
func labelName(addr uint32, labelType LabelType) string {
	prefix := "loc_"
	switch labelType {
	case SubroutineEntry:
		prefix = "sub_"
	}
	return fmt.Sprintf("%s%04X", prefix, addr)
}

// Hexdump prints data in the style of the 'hexdump -C' command.
func Hexdump(data []byte) {
	const bytesPerLine = 16
	for i := 0; i < len(data); i += bytesPerLine {
		// Print the offset for the current line.
		fmt.Printf("%08x  ", i)

		// Print the hex values for the bytes in the line.
		for j := 0; j < bytesPerLine; j++ {
			if j == 8 {
				fmt.Print(" ") // Add an extra space in the middle.
			}
			if i+j < len(data) {
				fmt.Printf("%02x ", data[i+j])
			} else {
				fmt.Print("   ") // Pad with spaces if the line is short.
			}
		}

		// Print the ASCII representation.
		fmt.Print(" |")
		end := i + bytesPerLine
		if end > len(data) {
			end = len(data)
		}
		for _, b := range data[i:end] {
			if b >= 32 && b <= 126 {
				fmt.Printf("%c", b)
			} else {
				fmt.Print(".") // Use a dot for non-printable characters.
			}
		}
		fmt.Println("|")
	}
}

// normalizeMovepForAssembly rewrites movep operand text into a form the
// assembler's parser accepts. The disassembler uses canonical forms for
// Decode, but the final rendering needs slight tweaks for round-trip
// assembly.
func normalizeMovepForAssembly(s string) string {
	// Handle two common shapes:
	// 1) "(N,aX),dY" -> "N(aX),dY"
	// 2) "dY,(N,aX)" -> "dY,N(aX)"
	if len(s) == 0 {
		return s
	}
	// Replace any occurrence of "(N,aX)" with "N(aX)" where N is digits or -digits.
	// This is intentionally simple — input is controlled by decode routines.
	out := s
	out = strings.ReplaceAll(out, "( ", "(")
	// Find patterns like "(123,a3)" or "(-2,a2)".
	for i := 0; i < len(out); i++ {
		if out[i] == '(' {
			// find closing ')'
			j := i + 1
			for j < len(out) && out[j] != ')' {
				j++
			}
			if j < len(out) && out[j] == ')' {
				token := out[i+1 : j]
				// token like "123,a3" or "-2,a2"
				parts := strings.Split(token, ",")
				if len(parts) == 2 && strings.HasPrefix(strings.TrimSpace(parts[1]), "a") {
					// rewrite
					repl := parts[0] + "(" + strings.TrimSpace(parts[1]) + ")"
					out = out[:i] + repl + out[j+1:]
					// restart scan
					i = -1
				}
			}
		}
	}
	return out
}

// rePCRelDisp matches the (disp,pc) form emitted by DecodeEA for PC-relative
// addressing mode 7/2. Captures the signed decimal displacement.
var rePCRelDisp = regexp.MustCompile(`\((-?\d+),pc\)`)

// parsePCRelDisp extracts the signed displacement from a "(disp,pc)" operand.
func parsePCRelDisp(operands string) (int64, bool) {
	sub := rePCRelDisp.FindStringSubmatch(operands)
	if len(sub) < 2 {
		return 0, false
	}
	var disp int64
	if n, err := fmt.Sscanf(sub[1], "%d", &disp); n != 1 || err != nil {
		return 0, false
	}
	return disp, true
}

// pcRelBaseOffset returns the byte offset from the instruction address to the
// PC-relative displacement extension word. Normally +2, except for MOVEM and
// static bit operations which emit a 2-byte mask/bit-number word first (+4).
func pcRelBaseOffset(mn, operands string) int64 {
	if strings.HasPrefix(mn, "movem") {
		return 4
	}
	if (mn == "btst" || mn == "bchg" || mn == "bclr" || mn == "bset") && strings.HasPrefix(operands, "#") {
		return 4
	}
	return 2
}

// registerPCRelativeTargets records any in-bounds (disp,pc) targets into labels during Stage 2
// so backward and self PC-relative references always have labels emitted in Stage 3.
func registerPCRelativeTargets(mn, operands string, instrAddr uint32, totalLen uint32, labels map[uint32]LabelType) {
	baseOff := pcRelBaseOffset(mn, operands)
	for _, sub := range rePCRelDisp.FindAllStringSubmatch(operands, -1) {
		if len(sub) < 2 {
			continue
		}
		var disp int64
		if n, err := fmt.Sscanf(sub[1], "%d", &disp); n != 1 || err != nil {
			continue
		}
		targetInt := int64(instrAddr) + baseOff + disp
		if targetInt < 0 || uint32(targetInt) >= totalLen {
			continue
		}
		target := uint32(targetInt)
		if _, exists := labels[target]; !exists {
			labels[target] = JumpTarget
		}
	}
}

// resolvePCRelativeOperands replaces in-bounds (disp,pc) operand forms with label
// references. For jmp/jsr, it preserves explicit label(pc) syntax so reassembly
// keeps the 4-byte PC-relative encoding instead of expanding to 6-byte absolute long.
func resolvePCRelativeOperands(mn, operands string, instrAddr uint32, totalLen uint32, labels map[uint32]LabelType) string {
	baseOff := pcRelBaseOffset(mn, operands)
	keepExplicitPC := mn == "jmp" || mn == "jsr"
	return rePCRelDisp.ReplaceAllStringFunc(operands, func(m string) string {
		sub := rePCRelDisp.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		var disp int64
		if n, err := fmt.Sscanf(sub[1], "%d", &disp); n != 1 || err != nil {
			return m
		}
		targetInt := int64(instrAddr) + baseOff + disp
		if targetInt < 0 || uint32(targetInt) >= totalLen {
			return m
		}
		target := uint32(targetInt)
		lt, exists := labels[target]
		if !exists {
			lt = JumpTarget
			labels[target] = lt
		}
		name := labelName(target, lt)
		if keepExplicitPC {
			return name + "(pc)"
		}
		return name
	})
}
