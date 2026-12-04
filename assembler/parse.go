package assembler

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Urethramancer/m68k/cpu"
)

// Mnemonic represents a parsed instruction mnemonic.
type Mnemonic struct {
	Value string
	Size  cpu.Size
}

// Operand represents a parsed instruction operand.
type Operand struct {
	Mode           uint16
	Register       uint16
	ExtensionWords []uint16
	Raw            string
	Label          string
}

// IsImmediate returns true if this operand is an immediate constant.
func (o *Operand) IsImmediate() bool {
	return o.Mode == cpu.ModeOther && o.Register == cpu.RegImmediate
}

var (
	reDataRegister       = regexp.MustCompile(`(?i)^d([0-7])$`)
	reAddressRegister    = regexp.MustCompile(`(?i)^a([0-7])$`)
	reAddressIndirect    = regexp.MustCompile(`(?i)^\(a([0-7])\)$`)
	reAddressPostInc     = regexp.MustCompile(`(?i)^\(a([0-7])\)\+$`)
	reAddressPreDec      = regexp.MustCompile(`(?i)^-\(a([0-7])\)$`)
	reAddressDisp        = regexp.MustCompile(`(?i)^([a-zA-Z0-9_\$\-%+]+)\(a([0-7])\)$`)
	reAbsoluteParenShort = regexp.MustCompile(`(?i)^\(([a-zA-Z0-9_\$\-%+]+)\)\.w$`)
	reAbsoluteParenLong  = regexp.MustCompile(`(?i)^\(([a-zA-Z0-9_\$\-%+]+)\)\.l$`)
	reAbsoluteDollarSize = regexp.MustCompile(`(?i)^\$([a-fA-F0-9]+)\.(w|l)$`)
	reAddressIndex       = regexp.MustCompile(`(?i)^([a-zA-Z0-9_\$\-%+]*)\(a([0-7]),\s*(d|a)([0-7])\.(w|l)\)$`)
	rePCRelDispParen     = regexp.MustCompile(`(?i)^\(([a-zA-Z0-9_\$\-%+]+),\s*pc\)$`)
	rePCRelDisp          = regexp.MustCompile(`(?i)^([a-zA-Z0-9_\$\-%+]+)\(pc\)$`)
	rePCRelIndex         = regexp.MustCompile(`(?i)^([a-zA-Z0-9_\$\-%+]*)\(pc,\s*(d|a)([0-7])\.(w|l)\)$`)
	reAbsoluteSimple     = regexp.MustCompile(`(?i)^\$[a-fA-F0-9]+$`)
	reLabel              = regexp.MustCompile(`(?i)^[a-z_][a-z0-9_]*$`)
	reRegListPart        = regexp.MustCompile(`(?i)^[da][0-7](-[da][0-7])?$`)
)

// ParseMnemonic splits an instruction like "MOVE.W" → ("move", SizeWord).
func ParseMnemonic(s string) (Mnemonic, error) {
	parts := strings.Split(strings.ToLower(s), ".")
	if len(parts) > 2 {
		return Mnemonic{}, fmt.Errorf("invalid mnemonic format: %s", s)
	}
	mn := Mnemonic{Value: parts[0], Size: cpu.SizeInvalid}
	if len(parts) == 2 {
		switch parts[1] {
		case "b":
			mn.Size = cpu.SizeByte
		case "s":
			if !isBranchMnemonic(mn.Value) {
				return mn, fmt.Errorf("size suffix .s is only valid for branch instructions: %s", s)
			}
			mn.Size = cpu.SizeByte
		case "w":
			mn.Size = cpu.SizeWord
		case "l":
			mn.Size = cpu.SizeLong
		default:
			return mn, fmt.Errorf("invalid size suffix: %s", parts[1])
		}
	}
	return mn, nil
}

// parseOperand converts an operand string into a structured Operand.
// It acts as a dispatcher, trying different logical groups of addressing modes in order.
func (asm *assembler) parseOperand(s string) (Operand, error) {
	s = strings.TrimSpace(s)

	// Parse immediates before normalising SP so symbols named "sp" (#sp) are preserved.
	if op, ok, err := asm.tryParseImmediateMode(s); ok || err != nil {
		return op, err
	}

	// Normalise the SP alias to A7 in register positions so all register regexes match.
	s = normaliseSP(s)

	// Handle special registers first
	if op, ok, err := tryParseStatusReg(s); ok || err != nil {
		return op, err
	}

	// Try each group of modes in a specific order to avoid ambiguity.
	// More complex/specific patterns should be tried before more general ones.
	if op, ok, err := asm.tryParseIndexedModes(s); ok || err != nil {
		return op, err
	}
	if op, ok, err := asm.tryParseRegisterModes(s); ok || err != nil {
		return op, err
	}
	if op, ok, err := asm.tryParsePCModes(s); ok || err != nil {
		return op, err
	}
	if op, ok, err := asm.tryParseAbsoluteModes(s); ok || err != nil {
		return op, err
	}

	// Check for MOVEM-style register lists (e.g. "d0-d3/a0/a6").
	if isRegListCandidate(s) {
		op := Operand{Raw: s, Mode: cpu.ModeOther, Register: RegRegList}
		return op, nil
	}

	// Finally, if nothing else matches, check if it's a bare label.
	if op, ok, err := tryParseBareLabel(s); ok || err != nil {
		return op, err
	}

	return Operand{}, fmt.Errorf("unknown operand format: %s", s)
}

func isRegListCandidate(s string) bool {
	if !strings.Contains(s, "/") && !strings.Contains(s, "-") {
		return false
	}
	parts := strings.Split(s, "/")
	for _, p := range parts {
		if !reRegListPart.MatchString(strings.TrimSpace(p)) {
			return false
		}
	}
	return len(parts) > 0
}

// Helper Functions for Parsing Operand Groups

// tryParseStatusReg handles sr, ccr, and usp.
func tryParseStatusReg(s string) (Operand, bool, error) {
	lcs := strings.ToLower(s)
	if lcs == "sr" || lcs == "ccr" || lcs == "usp" {
		op := Operand{Raw: s, Mode: cpu.ModeOther, Register: RegStatus}
		return op, true, nil
	}
	return Operand{}, false, nil
}

// tryParseIndexedModes handles (d8,An,Xn) and (d8,PC,Xn).
func (asm *assembler) tryParseIndexedModes(s string) (Operand, bool, error) {
	if m := reAddressIndex.FindStringSubmatch(s); m != nil {
		op, err := asm.parseAddressIndex(m)
		return op, true, err
	}
	if m := rePCRelIndex.FindStringSubmatch(s); m != nil {
		op, err := asm.parsePCRelIndex(m)
		return op, true, err
	}
	return Operand{}, false, nil
}

// normaliseSP replaces the SP alias with A7 in an operand string so that
// register-matching regexes (which expect a[0-7]) work transparently.
// Handles bare SP, (SP), (SP)+, -(SP), d16(SP), and indexed forms.
var reSP = regexp.MustCompile(`(?i)\bsp\b`)

func normaliseSP(s string) string {
	// Do not rewrite SP when it is the label in sp(pc) or (sp,pc).
	if rePCRelDisp.MatchString(s) || rePCRelDispParen.MatchString(s) {
		return s
	}
	return reSP.ReplaceAllStringFunc(s, func(m string) string {
		// Preserve original case style: SP→A7, sp→a7, Sp→A7
		if m[0] >= 'A' && m[0] <= 'Z' {
			return "A7"
		}
		return "a7"
	})
}

// tryParseRegisterModes handles Dn, An, (An), (An)+, -(An), and (d16,An).
func (asm *assembler) tryParseRegisterModes(s string) (Operand, bool, error) {
	op := Operand{Raw: s}
	if m := reDataRegister.FindStringSubmatch(s); m != nil {
		reg, _ := strconv.Atoi(m[1])
		op.Mode = cpu.ModeData
		op.Register = uint16(reg)
		return op, true, nil
	}
	if m := reAddressRegister.FindStringSubmatch(s); m != nil {
		reg, _ := strconv.Atoi(m[1])
		op.Mode = cpu.ModeAddr
		op.Register = uint16(reg)
		return op, true, nil
	}
	if m := reAddressIndirect.FindStringSubmatch(s); m != nil {
		reg, _ := strconv.Atoi(m[1])
		op.Mode = cpu.ModeAddrInd
		op.Register = uint16(reg)
		return op, true, nil
	}
	if m := reAddressPostInc.FindStringSubmatch(s); m != nil {
		reg, _ := strconv.Atoi(m[1])
		op.Mode = cpu.ModeAddrPostInc
		op.Register = uint16(reg)
		return op, true, nil
	}
	if m := reAddressPreDec.FindStringSubmatch(s); m != nil {
		reg, _ := strconv.Atoi(m[1])
		op.Mode = cpu.ModeAddrPreDec
		op.Register = uint16(reg)
		return op, true, nil
	}
	if m := reAddressDisp.FindStringSubmatch(s); m != nil {
		disp, err := asm.parseConstant(m[1])
		if err != nil {
			return op, false, err
		}
		if disp < -32768 || disp > 32767 {
			return op, true, fmt.Errorf("address displacement out of 16-bit range: %d", disp)
		}
		reg, _ := strconv.Atoi(m[2])
		op.Mode = cpu.ModeAddrDisp
		op.Register = uint16(reg)
		op.ExtensionWords = []uint16{uint16(int16(disp))}
		return op, true, nil
	}
	return Operand{}, false, nil
}

// tryParsePCModes handles (label,pc) and label(pc).
func (asm *assembler) tryParsePCModes(s string) (Operand, bool, error) {
	op := Operand{Raw: s}
	if m := rePCRelDispParen.FindStringSubmatch(s); m != nil {
		op.Mode = cpu.ModeOther
		op.Register = cpu.ModePCRelative
		inner := m[1]
		if val, err := asm.parseConstant(inner); err == nil {
			if val < -32768 || val > 32767 {
				return op, true, fmt.Errorf("pc-relative displacement out of 16-bit range: %d", val)
			}
			op.ExtensionWords = []uint16{uint16(int16(val))}
		} else {
			op.Label = strings.ToLower(inner)
		}
		return op, true, nil
	}
	if m := rePCRelDisp.FindStringSubmatch(s); m != nil {
		op.Mode = cpu.ModeOther
		op.Register = cpu.ModePCRelative
		inner := m[1]
		if val, err := asm.parseConstant(inner); err == nil {
			if val < -32768 || val > 32767 {
				return op, true, fmt.Errorf("pc-relative displacement out of 16-bit range: %d", val)
			}
			op.ExtensionWords = []uint16{uint16(int16(val))}
		} else {
			op.Label = strings.ToLower(inner)
		}
		return op, true, nil
	}
	return Operand{}, false, nil
}

// tryParseAbsoluteModes handles all absolute addressing forms.
func (asm *assembler) tryParseAbsoluteModes(s string) (Operand, bool, error) {
	op := Operand{Raw: s}
	if m := reAbsoluteParenShort.FindStringSubmatch(s); m != nil {
		val, err := asm.parseConstant(m[1])
		if err != nil {
			return op, false, err
		}
		if val < -32768 || val > 0xFFFF {
			return op, true, fmt.Errorf("absolute short address out of 16-bit range: %d", val)
		}
		op.Mode = cpu.ModeOther
		op.Register = cpu.RegAbsShort
		op.ExtensionWords = []uint16{uint16(val)}
		return op, true, nil
	}
	if m := reAbsoluteParenLong.FindStringSubmatch(s); m != nil {
		val, err := asm.parseConstant(m[1])
		if err != nil {
			return op, false, err
		}
		if val < -0x80000000 || val > 0xFFFFFFFF {
			return op, true, fmt.Errorf("absolute long address out of 32-bit range: %d", val)
		}
		op.Mode = cpu.ModeOther
		op.Register = cpu.RegAbsLong
		op.ExtensionWords = []uint16{uint16(val >> 16), uint16(val)}
		return op, true, nil
	}
	if m := reAbsoluteDollarSize.FindStringSubmatch(s); m != nil {
		valStr, size := m[1], strings.ToLower(m[2])
		val, err := strconv.ParseInt(valStr, 16, 64)
		if err != nil {
			return op, false, fmt.Errorf("invalid hex constant: %s", valStr)
		}
		op.Mode = cpu.ModeOther
		if size == "w" {
			if val < 0 || val > 0xFFFF {
				return op, true, fmt.Errorf("absolute short address out of 16-bit range: $%s", valStr)
			}
			op.Register = cpu.RegAbsShort
			op.ExtensionWords = []uint16{uint16(val)}
		} else {
			if val < 0 || val > 0xFFFFFFFF {
				return op, true, fmt.Errorf("absolute long address out of 32-bit range: $%s", valStr)
			}
			op.Register = cpu.RegAbsLong
			op.ExtensionWords = []uint16{uint16(val >> 16), uint16(val)}
		}
		return op, true, nil
	}
	if m := reAbsoluteSimple.FindStringSubmatch(s); m != nil {
		val, err := asm.parseConstant(m[0])
		if err != nil {
			return op, false, err
		}
		// Absolute short (xxx).W is sign-extended to 32 bits on MC68000,
		// so only addresses in [-32768, 0x7FFF] fit without sign-extension distortion.
		if val >= -32768 && val <= 0x7FFF {
			op.Mode = cpu.ModeOther
			op.Register = cpu.RegAbsShort
			op.ExtensionWords = []uint16{uint16(val)}
		} else {
			op.Mode = cpu.ModeOther
			op.Register = cpu.RegAbsLong
			op.ExtensionWords = []uint16{uint16(val >> 16), uint16(val)}
		}
		return op, true, nil
	}
	return Operand{}, false, nil
}

// tryParseImmediateMode handles #<data>.
func (asm *assembler) tryParseImmediateMode(s string) (Operand, bool, error) {
	if !strings.HasPrefix(s, "#") {
		return Operand{}, false, nil
	}

	op := Operand{Raw: s}
	val, err := asm.parseConstant(s[1:]) // Parse the string after the '#'
	if err != nil {
		return op, false, err
	}

	op.Mode = cpu.ModeOther
	op.Register = cpu.RegImmediate
	if val > 0xFFFF || val < -32768 {
		op.ExtensionWords = []uint16{uint16(val >> 16), uint16(val)}
	} else {
		op.ExtensionWords = []uint16{uint16(val)}
	}
	return op, true, nil
}

// tryParseBareLabel handles an operand that is just a label.
func tryParseBareLabel(s string) (Operand, bool, error) {
	if reLabel.MatchString(s) {
		op := Operand{
			Raw:      s,
			Mode:     cpu.ModeOther,
			Register: RegLabel,
			Label:    strings.ToLower(s),
		}
		return op, true, nil
	}
	return Operand{}, false, nil
}

// parseAddressIndex handles (d8,An,Xn)
func (asm *assembler) parseAddressIndex(m []string) (Operand, error) {
	op := Operand{Raw: m[0], Mode: cpu.ModeAddrIndex}
	var ext uint16

	var disp int64
	if m[1] != "" {
		var err error
		disp, err = asm.parseConstant(m[1])
		if err != nil {
			return op, err
		}
		// Validate signed 8-bit displacement range
		if disp < -128 || disp > 127 {
			return op, fmt.Errorf("index displacement out of 8-bit range: %d", disp)
		}
	}
	// signed 8-bit displacement
	ext |= uint16(uint8(int8(disp)))

	an, _ := strconv.Atoi(m[2])
	op.Register = uint16(an)

	xnType := strings.ToLower(m[3])
	xn, _ := strconv.Atoi(m[4])
	ext |= (uint16(xn) << 12)
	if xnType == "a" {
		ext |= 0x8000
	}
	if strings.ToLower(m[5]) == "l" {
		ext |= 0x0800
	}

	op.ExtensionWords = []uint16{ext}
	return op, nil
}

// parsePCRelIndex handles (d8,PC,Xn)
func (asm *assembler) parsePCRelIndex(m []string) (Operand, error) {
	op := Operand{Raw: m[0], Mode: cpu.ModeOther, Register: cpu.RegPCIndex}
	var ext uint16

	var disp int64
	if m[1] != "" {
		var err error
		disp, err = asm.parseConstant(m[1])
		if err != nil {
			if reLabel.MatchString(m[1]) {
				op.Label = strings.ToLower(m[1])
			} else {
				return op, err
			}
		} else {
			// Validate signed 8-bit displacement range
			if disp < -128 || disp > 127 {
				return op, fmt.Errorf("pc-index displacement out of 8-bit range: %d", disp)
			}
		}
	}
	ext |= uint16(uint8(int8(disp)))

	xnType := strings.ToLower(m[2])
	xn, _ := strconv.Atoi(m[3])
	ext |= (uint16(xn) << 12)
	if xnType == "a" {
		ext |= 0x8000
	}
	if strings.ToLower(m[4]) == "l" {
		ext |= 0x0800
	}

	op.ExtensionWords = []uint16{ext}
	return op, nil
}

// parseConstant converts numeric or symbolic expressions to int64.
func (asm *assembler) parseConstant(s string) (int64, error) {
	s = strings.TrimSpace(strings.TrimPrefix(s, "#"))

	// Character literal ('A') with improved escape handling
	if len(s) >= 3 && s[0] == '\'' && s[len(s)-1] == '\'' {
		content := s[1 : len(s)-1]
		if content == "" {
			return 0, fmt.Errorf("empty character literal")
		}
		// If it starts with a backslash, handle escapes.
		if content[0] == '\\' {
			// Common single-character escapes
			switch content {
			case "\\n":
				return int64('\n'), nil
			case "\\r":
				return int64('\r'), nil
			case "\\t":
				return int64('\t'), nil
			case "\\'":
				return int64('\''), nil
			case "\\\"":
				return int64('"'), nil
			case "\\\\":
				return int64('\\'), nil
			}

			// Hex escape \xHH
			if len(content) >= 3 && (content[1] == 'x' || content[1] == 'X') {
				v, err := strconv.ParseInt(content[2:], 16, 64)
				if err != nil || v < 0 || v > 0xFF {
					return 0, fmt.Errorf("invalid hex escape in character literal: %s", s)
				}
				return v, nil
			}

			// Octal escape \NNN (up to 3 octal digits)
			if len(content) >= 2 && len(content) <= 4 {
				v, err := strconv.ParseInt(content[1:], 8, 64)
				if err == nil && v >= 0 && v <= 0xFF {
					return v, nil
				}
			}

			return 0, fmt.Errorf("invalid escape sequence in character literal: %s", s)
		}

		if len(content) != 1 {
			return 0, fmt.Errorf("character literal must contain a single character: %s", s)
		}
		return int64(content[0]), nil
	}

	// Symbol lookup
	if asm != nil {
		if val, ok := asm.symbols[strings.ToLower(s)]; ok {
			return val, nil
		}
	}

	// Handle leading sign before base prefix (e.g. -$10, -0x10, -%1010).
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}

	base := 10
	switch {
	case strings.HasPrefix(s, "$"):
		s = s[1:]
		base = 16
	case strings.HasPrefix(strings.ToLower(s), "0x"):
		s = s[2:]
		base = 16
	case strings.HasPrefix(s, "%"):
		s = s[1:]
		base = 2
	}

	if neg {
		s = "-" + s
	}
	val, err := strconv.ParseInt(s, base, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid number format: %s", s)
	}
	return val, nil
}
