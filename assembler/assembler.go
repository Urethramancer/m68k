// Package assembler implements a Motorola 68000 assembler that translates
// assembly source text into flat big-endian machine code.
package assembler

import (
	"fmt"
	"os"
	"strings"

	"github.com/Urethramancer/m68k/cpu"
)

const (
	// RegRegList is a placeholder register value indicating a MOVEM register list.
	RegRegList = 0xFD
	// RegLabel is a placeholder register value indicating a label to be resolved.
	RegLabel = 0xFE
	// RegStatus is a placeholder register value indicating a status register (SR/CCR/USP).
	RegStatus = 0xFFFF
)

// equDef stores a deferred EQU definition for resolution across passes.
type equDef struct {
	name string
	expr string
	line int
}

// assembler holds the internal state for a single assembly run.
type assembler struct {
	symbols     map[string]int64
	labels      map[string]uint32
	equs        []equDef
	baseAddress uint32
}

func newAssembler() *assembler {
	return &assembler{
		symbols: make(map[string]int64),
		labels:  make(map[string]uint32),
	}
}

// Assemble takes MC68000 assembly source and a base address, and returns the
// assembled machine code as a big-endian byte slice.
func Assemble(src string, baseAddress uint32) ([]byte, error) {
	asm := newAssembler()
	return asm.assemble(src, baseAddress)
}

// AssembleFile reads the named source file and assembles it. It is a
// convenience wrapper around Assemble.
func AssembleFile(path string, baseAddress uint32) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Assemble(string(data), baseAddress)
}

func (asm *assembler) assemble(src string, baseAddress uint32) ([]byte, error) {
	asm.baseAddress = baseAddress
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	nodes, err := asm.parseLines(lines)
	if err != nil {
		return nil, fmt.Errorf("parsing error: %w", err)
	}

	for pass := 0; ; pass++ {
		changed, err := asm.runSizingPass(nodes)
		if err != nil {
			return nil, fmt.Errorf("pass %d failed: %w", pass+1, err)
		}
		if !changed {
			break
		}
		if pass > 10 {
			return nil, fmt.Errorf("failed to stabilize label addresses after 10 passes")
		}
	}

	// Verify all EQU definitions resolved cleanly.
	for _, eq := range asm.equs {
		if _, err := asm.parseConstant(eq.expr); err != nil {
			return nil, fmt.Errorf("line %d: invalid equ value for %s: %v", eq.line, eq.name, err)
		}
	}

	// Final Code Generation Pass
	var out []byte
	pc := baseAddress
	hasEmitted := false

	for _, n := range nodes {
		if n.Type == NodeLabel {
			hasEmitted = true
			continue
		}

		if n.Type == NodeDirective {
			// Handle directives that affect PC, emit padding, or generate raw bytes.
			dirName := strings.TrimPrefix(strings.ToLower(n.Parts[0]), ".")
			switch dirName {
			case "org":
				if len(n.Parts) < 2 {
					return nil, fmt.Errorf("org requires an address operand")
				}
				addr, err := asm.parseConstant(n.Parts[1])
				if err != nil {
					return nil, fmt.Errorf("invalid org address '%s': %w", n.Parts[1], err)
				}
				if addr < 0 || addr > 0xFFFFFFFF {
					return nil, fmt.Errorf("org address 0x%X is out of range", addr)
				}
				target := uint32(addr)
				if hasEmitted {
					if target < pc {
						return nil, fmt.Errorf("org address 0x%X moves backwards from current PC 0x%X", target, pc)
					}
					if target > pc {
						out = append(out, make([]byte, target-pc)...)
					}
				}
				pc = target
				continue
			case "even":
				if pc%2 != 0 {
					out = append(out, 0x00)
					pc++
					hasEmitted = true
				}
				continue
			default:
				// For data-emitting directives, generate bytes directly.
				bytes, err := asm.generateDirectiveCode(n)
				if err != nil {
					return nil, fmt.Errorf("final generation failed for '%v': %w", n.Parts, err)
				}
				if len(bytes) > 0 {
					out = append(out, bytes...)
					pc += uint32(len(bytes))
					hasEmitted = true
				}
			}
		} else {
			if pc%2 != 0 {
				return nil, fmt.Errorf("instruction '%v' at odd address 0x%X (add .even directive)", n.Parts, pc)
			}
			// For instructions, generate words and convert to bytes.
			words, err := asm.generateInstructionCode(n, pc, true)
			if err != nil {
				return nil, fmt.Errorf("final generation failed for '%v': %w", n.Parts, err)
			}

			if len(words) > 0 {
				bytes := cpu.WordsToBytes(words)
				out = append(out, bytes...)
				pc += uint32(len(bytes))
				hasEmitted = true
			}
		}
	}

	return out, nil
}

// resolveEqus evaluates all pending EQU definitions iteratively until no more
// values change in the current pass.
func (asm *assembler) resolveEqus() bool {
	changed := false
	for progress := true; progress; {
		progress = false
		for _, eq := range asm.equs {
			val, err := asm.parseConstant(eq.expr)
			if err != nil {
				continue
			}
			if prev, ok := asm.symbols[eq.name]; !ok || prev != val {
				asm.symbols[eq.name] = val
				changed = true
				progress = true
			}
		}
	}
	return changed
}

// runSizingPass executes one sizing/label resolution pass and returns true if anything changed.
func (asm *assembler) runSizingPass(nodes []*Node) (bool, error) {
	pc := asm.baseAddress
	changed := asm.resolveEqus()

	for _, n := range nodes {
		if n.Type == NodeLabel {
			if addr, ok := asm.labels[n.Label]; !ok || addr != pc {
				asm.labels[n.Label] = pc
				changed = true
			}
			continue
		}

		oldSize := n.Size
		var size uint32

		if n.Type == NodeDirective {
			dirName := strings.TrimPrefix(strings.ToLower(n.Parts[0]), ".")
			switch dirName {
			case "org":
				if len(n.Parts) < 2 {
					return false, fmt.Errorf("org requires an address operand")
				}
				addr, err := asm.parseConstant(n.Parts[1])
				if err != nil {
					// Defer unresolved forward EQU in ORG until resolved; final pass will report if still invalid.
					continue
				}
				if addr < 0 || addr > 0xFFFFFFFF {
					return false, fmt.Errorf("org address 0x%X is out of range", addr)
				}
				// Allow layout to converge before enforcing backwards ORG on the final pass.
				pc = uint32(addr)
				continue
			}
			// For all other directives, get their size.
			dirSize, err := asm.getDirectiveSize(n, pc)
			if err != nil {
				return false, err
			}
			size = dirSize
		} else { // NodeInstruction
			// Use getSizeBra for accurate branch sizing.
			if isBranchMnemonic(n.Mnemonic.Value) {
				size = asm.getSizeBra(n, pc)
			} else if strings.HasPrefix(n.Mnemonic.Value, "db") {
				// DBcc is always 4 bytes (opword + 16-bit displacement).
				size = 4
			} else {
				// For other instructions, generate to find size.
				words, err := asm.generateInstructionCode(n, pc, false)
				if err != nil {
					if oldSize > 0 {
						size = oldSize
					} else {
						size = 2
					}
				} else {
					size = uint32(len(words) * 2)
				}
			}
		}

		if oldSize != size {
			n.Size = size
			changed = true
		}
		pc += size
	}
	if asm.resolveEqus() {
		changed = true
	}
	return changed, nil
}

// generateInstructionCode is the single source of truth for instruction binary generation.
func (asm *assembler) generateInstructionCode(n *Node, pc uint32, finalPass bool) ([]uint16, error) {
	operands := make([]Operand, len(n.Operands))
	copy(operands, n.Operands)

	// The M68k calculates PC-relative offsets from the address of the displacement
	// extension word. Normally that is pc + 2, except for instructions that emit an
	// extra extension word (register mask or static bit number) before the EA.
	offsetPC := pc + 2
	mnLower := strings.ToLower(n.Mnemonic.Value)
	if mnLower == "movem" {
		offsetPC = pc + 4
	} else if (mnLower == "btst" || mnLower == "bchg" || mnLower == "bclr" || mnLower == "bset") &&
		len(operands) == 2 && operands[0].IsImmediate() {
		offsetPC = pc + 4
	}

	for i := range operands {
		op := &operands[i]

		// Resolve deferred expressions on addressing modes.
		if op.Expr != "" {
			val, err := asm.parseConstant(op.Expr)
			if err != nil {
				if finalPass {
					return nil, fmt.Errorf("cannot resolve expression '%s': %w", op.Expr, err)
				}
				// Keep worst-case placeholder size during sizing pass.
				if op.IsImmediate() {
					op.Raw = "#$10000"
				}
				continue
			}

			switch {
			case op.Mode == cpu.ModeAddrDisp:
				if val < -32768 || val > 32767 {
					if finalPass {
						return nil, fmt.Errorf("address displacement out of 16-bit range: %d", val)
					}
					continue
				}
				op.ExtensionWords = []uint16{uint16(int16(val))}
			case op.Mode == cpu.ModeAddrIndex:
				if val < -128 || val > 127 {
					if finalPass {
						return nil, fmt.Errorf("index displacement out of 8-bit range: %d", val)
					}
					continue
				}
				op.ExtensionWords = []uint16{(op.ExtensionWords[0] & 0xFF00) | uint16(uint8(int8(val)))}
			case op.Mode == cpu.ModeOther && op.Register == cpu.RegAbsShort:
				if val < -32768 || val > 0xFFFF {
					if finalPass {
						return nil, fmt.Errorf("absolute short address out of 16-bit range: %d", val)
					}
					continue
				}
				op.ExtensionWords = []uint16{uint16(val)}
			case op.Mode == cpu.ModeOther && op.Register == cpu.RegAbsLong:
				if val < -0x80000000 || val > 0xFFFFFFFF {
					if finalPass {
						return nil, fmt.Errorf("absolute long address out of 32-bit range: %d", val)
					}
					continue
				}
				op.ExtensionWords = []uint16{uint16(val >> 16), uint16(val)}
			case op.Mode == cpu.ModeOther && op.Register == cpu.ModePCRelative:
				offset := val
				if asm.exprUsesLabel(op.Expr) {
					offset = val - int64(offsetPC)
				}
				if offset < -32768 || offset > 32767 {
					if finalPass {
						return nil, fmt.Errorf("pc-relative reference to '%s' is out of range (%d)", op.Expr, offset)
					}
					continue
				}
				op.ExtensionWords = []uint16{uint16(int16(offset))}
			case op.Mode == cpu.ModeOther && op.Register == cpu.RegPCIndex:
				offset := val
				if asm.exprUsesLabel(op.Expr) {
					offset = val - int64(offsetPC)
				}
				if offset < -128 || offset > 127 {
					if finalPass {
						return nil, fmt.Errorf("pc-indexed reference to '%s' is out of 8-bit range (%d)", op.Expr, offset)
					}
					continue
				}
				op.ExtensionWords = []uint16{(op.ExtensionWords[0] & 0xFF00) | uint16(uint8(int8(offset)))}
			case op.IsImmediate():
				// Value is now resolvable via parseImmediate(op.Raw).
			}
			continue
		}

		isBareLabel := op.Mode == cpu.ModeOther && op.Register == RegLabel
		if !isBareLabel {
			continue
		}

		if isBranchMnemonic(n.Mnemonic.Value) || strings.HasPrefix(mnLower, "db") {
			// Branches and DBcc calculate their own PC-relative displacement in assembleFlow/assembleDbcc.
			continue
		}

		if target, ok := asm.labels[op.Label]; ok {
			offset := int32(target) - int32(offsetPC)
			// For bare labels, the assembler chooses the best mode, but only
			// for operand positions where PC-relative addressing is legal.
			if pcRelativeAllowed(n.Mnemonic, i, len(operands)) && offset >= -32768 && offset <= 32767 {
				op.Register = cpu.ModePCRelative
				op.ExtensionWords = []uint16{uint16(int16(offset))}
			} else {
				op.Register = cpu.ModeAbsLong
				op.ExtensionWords = []uint16{uint16(target >> 16), uint16(target)}
			}
			continue
		}

		if symVal, ok := asm.symbols[op.Label]; ok {
			if symVal < -32768 || symVal > 0xFFFFFFFF {
				if finalPass {
					return nil, fmt.Errorf("symbol '%s' address out of 32-bit range: %d", op.Label, symVal)
				}
				op.Register = cpu.ModeAbsLong
				op.ExtensionWords = []uint16{0, 0}
				continue
			}
			if symVal >= -32768 && symVal <= 0x7FFF {
				op.Register = cpu.RegAbsShort
				op.ExtensionWords = []uint16{uint16(symVal)}
			} else {
				op.Register = cpu.RegAbsLong
				op.ExtensionWords = []uint16{uint16(symVal >> 16), uint16(symVal)}
			}
			continue
		}

		if finalPass {
			return nil, fmt.Errorf("undefined label: %s", op.Label)
		}
		// Sizing pass: assume worst-case (absolute long) for forward refs.
		op.Register = cpu.ModeAbsLong
		op.ExtensionWords = []uint16{0, 0}
	}

	if len(operands) > 0 {
		for i := range operands {
			raw := strings.ToLower(strings.TrimSpace(operands[i].Raw))
			if raw == "sr" || raw == "ccr" || raw == "usp" {
				return asm.assembleStatus(n.Mnemonic, operands)
			}
		}
	}

	switch n.Mnemonic.Value {
	case "movem":
		return asm.assembleMovem(n.Mnemonic, operands)
	case "movep":
		return asm.assembleMovep(n.Mnemonic, operands)
	case "move", "movea", "moveq":
		return asm.assembleMove(n.Mnemonic, operands)
	case "add", "adda", "sub", "suba", "mulu", "muls", "divu", "divs", "addx", "subx", "addq", "subq", "addi", "subi":
		return asm.assembleMath(n.Mnemonic, operands)
	case "and", "or", "eor", "not", "andi", "ori", "eori":
		return asm.assembleLogical(n.Mnemonic, operands)
	case "lea", "pea":
		return asm.assembleAddressMode(n.Mnemonic, operands)
	case "link", "unlk":
		return asm.assembleStack(n.Mnemonic, operands)
	case "cmp", "cmpa", "cmpi", "cmpm", "tst", "chk":
		return asm.assembleCompare(n.Mnemonic, operands)
	case "abcd", "sbcd", "nbcd":
		return asm.assembleBcd(n.Mnemonic, operands)
	case "clr", "neg", "negx", "swap", "ext", "tas", "exg", "reset", "stop", "nop", "illegal":
		return asm.assembleMisc(n.Mnemonic, operands)
	case "btst", "bset", "bclr", "bchg", "lsl", "lsr", "asl", "asr", "rol", "ror", "roxl", "roxr":
		return asm.assembleBitwise(n.Mnemonic, operands)
	case "trap", "trapv":
		return asm.assembleTrap(n.Mnemonic, operands)
	case "rte", "rtr", "rts", "jmp", "jsr", "bra", "bsr", "bhi", "bls", "bcc", "bcs", "bne", "beq", "bvc", "bvs", "bpl", "bmi", "bge", "blt", "bgt", "ble":
		return asm.assembleFlow(n.Mnemonic, operands, asm.labels, pc, n.Size)
	default:
		if strings.HasPrefix(n.Mnemonic.Value, "s") {
			return asm.assembleScc(n.Mnemonic, operands)
		}
		if strings.HasPrefix(n.Mnemonic.Value, "db") {
			return asm.assembleDbcc(n.Mnemonic, operands, asm.labels, pc)
		}

		if !finalPass {
			// Sizing pass: assume a worst-case size for unknown instructions.
			return []uint16{0, 0, 0}, nil
		}
		return nil, fmt.Errorf("unknown instruction: %s", n.Mnemonic.Value)
	}
}

// pcRelativeAllowed reports whether a bare label at the given operand position
// may be encoded as PC-relative without the user asking for it explicitly.
// PC-relative addressing is not alterable, so it must never be selected for a
// destination operand. For single-operand instructions only the EA consumers
// that explicitly permit PC-relative addressing are allowed.
func pcRelativeAllowed(mn Mnemonic, index, count int) bool {
	if count == 1 {
		return strings.ToLower(mn.Value) == "pea"
	}
	if strings.ToLower(mn.Value) == "btst" {
		return true
	}
	// For multi-operand instructions, only non-final (source) operands may
	// default to PC-relative addressing.
	return index < count-1
}

// isBranchMnemonic checks if an instruction is a variable-size branch (BRA/BSR/Bcc).
func isBranchMnemonic(val string) bool {
	switch val {
	case "bra", "bsr", "bhi", "bls", "bcc", "bcs", "bne", "beq", "bvc", "bvs", "bpl", "bmi", "bge", "blt", "bgt", "ble":
		return true
	default:
		return false
	}
}

func isEquDirective(s string) bool {
	return strings.EqualFold(s, "equ") || strings.EqualFold(s, ".equ")
}

func (asm *assembler) parseLines(lines []string) ([]*Node, error) {
	var nodes []*Node
	definedLabels := make(map[string]int)
	definedEqus := make(map[string]int)

	addEqu := func(name, expr string, lineNum int) error {
		if !reLabel.MatchString(name) {
			return fmt.Errorf("line %d: invalid symbol name '%s'", lineNum, name)
		}
		if strings.TrimSpace(expr) == "" {
			return fmt.Errorf("line %d: equ '%s' requires a value", lineNum, name)
		}
		key := strings.ToLower(name)
		if prev, ok := definedEqus[key]; ok {
			return fmt.Errorf("line %d: duplicate equ '%s' (previously defined on line %d)", lineNum, name, prev)
		}
		if prev, ok := definedLabels[key]; ok {
			return fmt.Errorf("line %d: symbol '%s' already defined as label on line %d", lineNum, name, prev)
		}
		definedEqus[key] = lineNum
		asm.equs = append(asm.equs, equDef{name: key, expr: expr, line: lineNum})
		return nil
	}

	for i, line := range lines {
		line = stripComment(line)
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "*") {
			continue
		}

		var label string
		if strings.Contains(line, ":") {
			parts := strings.SplitN(line, ":", 2)
			parsedLabel := strings.TrimSpace(parts[0])
			rest := strings.TrimSpace(parts[1])
			if parsedLabel == "" {
				return nil, fmt.Errorf("line %d: empty label before ':'", i+1)
			}
			if !strings.ContainsAny(parsedLabel, " \t") {
				restFields := strings.Fields(rest)
				if len(restFields) > 0 && isEquDirective(restFields[0]) {
					expr := strings.Join(restFields[1:], " ")
					if err := addEqu(parsedLabel, expr, i+1); err != nil {
						return nil, err
					}
					continue
				}
				if !reLabel.MatchString(parsedLabel) {
					return nil, fmt.Errorf("line %d: invalid label name '%s'", i+1, parsedLabel)
				}
				label = strings.ToLower(parsedLabel)
				if prev, ok := definedLabels[label]; ok {
					return nil, fmt.Errorf("line %d: duplicate label '%s' (previously defined on line %d)", i+1, parsedLabel, prev)
				}
				if prev, ok := definedEqus[label]; ok {
					return nil, fmt.Errorf("line %d: label '%s' already defined as equ on line %d", i+1, parsedLabel, prev)
				}
				definedLabels[label] = i + 1
				nodes = append(nodes, &Node{Type: NodeLabel, Label: label, Parts: []string{label + ":"}})
				line = rest
			}
		}
		if line == "" {
			continue
		}

		var mnemonic, operandStr string
		firstSpace := strings.IndexAny(line, " \t")
		if firstSpace == -1 {
			mnemonic = line
		} else {
			mnemonic = line[:firstSpace]
			operandStr = strings.TrimSpace(line[firstSpace:])
		}

		opFields := strings.Fields(operandStr)
		if len(opFields) >= 2 && isEquDirective(opFields[0]) {
			expr := strings.Join(opFields[1:], " ")
			if err := addEqu(mnemonic, expr, i+1); err != nil {
				return nil, err
			}
			continue
		}

		nodeParts := []string{mnemonic}
		if operandStr != "" {
			nodeParts = append(nodeParts, operandStr)
		}

		directiveCheck := strings.ToLower(strings.TrimPrefix(mnemonic, "."))
		switch directiveCheck {
		case "dc.b", "dc.w", "dc.l", "ds.b", "ds.w", "ds.l", "org", "even":
			nodes = append(nodes, &Node{Type: NodeDirective, Parts: nodeParts})
			continue
		}

		mn, err := ParseMnemonic(mnemonic)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}

		var operands []Operand
		if operandStr != "" {
			for _, s := range splitOperands(operandStr) {
				s = strings.TrimSpace(s)
				if s == "" {
					continue
				}
				op, err := asm.parseOperand(s)
				if err != nil {
					return nil, fmt.Errorf("line %d: error parsing operand '%s': %w", i+1, s, err)
				}
				operands = append(operands, op)
			}
		}

		nodes = append(nodes, &Node{Type: NodeInstruction, Mnemonic: mn, Operands: operands, Parts: nodeParts})
	}
	return nodes, nil
}

// stripComment removes any ';' comment outside single- or double-quoted literals.
func stripComment(line string) string {
	var quote rune
	escaped := false
	for i, r := range line {
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if r == '\\' {
				escaped = true
				continue
			}
			if r == quote {
				quote = 0
			}
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			continue
		}
		if r == ';' {
			return line[:i]
		}
	}
	return line
}

func splitOperands(s string) []string {
	var result []string
	parenLevel := 0
	var quote rune
	escaped := false
	last := 0
	for i, r := range s {
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if r == '\\' {
				escaped = true
				continue
			}
			if r == quote {
				quote = 0
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
		case '(':
			parenLevel++
		case ')':
			parenLevel--
		case ',':
			if parenLevel == 0 {
				result = append(result, strings.TrimSpace(s[last:i]))
				last = i + 1
			}
		}
	}
	result = append(result, strings.TrimSpace(s[last:]))
	return result
}
