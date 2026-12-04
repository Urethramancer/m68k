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

// assembler holds the internal state for a single assembly run.
type assembler struct {
	symbols     map[string]int64
	labels      map[string]uint32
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

	// Final Code Generation Pass
	var out []byte
	pc := baseAddress

	for _, n := range nodes {
		if n.Type == NodeLabel {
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
				if addr < 0 || addr > 0xFFFFFFFF || uint32(addr) < baseAddress {
					return nil, fmt.Errorf("org address 0x%X is out of range (base 0x%X)", addr, baseAddress)
				}
				target := uint32(addr)
				if target < pc {
					return nil, fmt.Errorf("org address 0x%X moves backwards from current PC 0x%X", target, pc)
				}
				if len(out) > 0 && target > pc {
					out = append(out, make([]byte, target-pc)...)
				}
				pc = target
				continue
			case "even":
				if pc%2 != 0 {
					out = append(out, 0x00)
					pc++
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
			}
		}
	}

	return out, nil
}

// runSizingPass executes one sizing/label resolution pass and returns true if anything changed.
func (asm *assembler) runSizingPass(nodes []*Node) (bool, error) {
	pc := asm.baseAddress
	changed := false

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
					return false, err
				}
				if addr < 0 || addr > 0xFFFFFFFF || uint32(addr) < asm.baseAddress {
					return false, fmt.Errorf("org address 0x%X is out of range (base 0x%X)", addr, asm.baseAddress)
				}
				if uint32(addr) < pc {
					return false, fmt.Errorf("org address 0x%X moves backwards from current PC 0x%X", uint32(addr), pc)
				}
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
					size = 2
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
	return changed, nil
}

// generateInstructionCode is the single source of truth for instruction binary generation.
func (asm *assembler) generateInstructionCode(n *Node, pc uint32, finalPass bool) ([]uint16, error) {
	operands := make([]Operand, len(n.Operands))
	copy(operands, n.Operands)

	for i := range operands {
		op := &operands[i]
		isBareLabel := op.Mode == cpu.ModeOther && op.Register == RegLabel
		// Check if the parser explicitly identified this as PC-relative with a label
		isExplicitPCRel := op.Mode == cpu.ModeOther && op.Register == cpu.ModePCRelative && op.Label != ""
		isExplicitPCIndex := op.Mode == cpu.ModeOther && op.Register == cpu.RegPCIndex && op.Label != ""

		if isBareLabel || isExplicitPCRel || isExplicitPCIndex {
			target, ok := asm.labels[op.Label]
			if !ok {
				if finalPass {
					return nil, fmt.Errorf("undefined label: %s", op.Label)
				}
				if isExplicitPCIndex {
					continue
				}
				// Sizing pass: assume worst-case (absolute long) for forward refs.
				op.Register = cpu.ModeAbsLong
				op.ExtensionWords = []uint16{0, 0}
				continue
			}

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
			offset := int32(target) - int32(offsetPC)

			if isBranchMnemonic(n.Mnemonic.Value) || strings.HasPrefix(mnLower, "db") {
				// Branches and DBcc calculate their own PC-relative displacement in assembleFlow/assembleDbcc.
				continue
			}

			if isExplicitPCIndex {
				if offset < -128 || offset > 127 {
					return nil, fmt.Errorf("pc-indexed reference to '%s' is out of 8-bit range (%d)", op.Label, offset)
				}
				op.ExtensionWords = []uint16{(op.ExtensionWords[0] & 0xFF00) | uint16(uint8(int8(offset)))}
				continue
			}

			// If the syntax was explicitly label(pc), it MUST be PC-relative.
			if isExplicitPCRel {
				if offset < -32768 || offset > 32767 {
					return nil, fmt.Errorf("pc-relative reference to '%s' is out of range", op.Label)
				}
				op.ExtensionWords = []uint16{uint16(int16(offset))}
				continue
			}

			// For bare labels, the assembler chooses the best mode, but only
			// for operand positions where PC-relative addressing is legal.
			if pcRelativeAllowed(n.Mnemonic, i, len(operands)) && offset >= -32768 && offset <= 32767 {
				op.Register = cpu.ModePCRelative
				op.ExtensionWords = []uint16{uint16(int16(offset))}
			} else {
				op.Register = cpu.ModeAbsLong
				op.ExtensionWords = []uint16{uint16(target >> 16), uint16(target)}
			}
		}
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
	case "cmp", "cmpa", "cmpi", "tst", "chk":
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

func (asm *assembler) parseLines(lines []string) ([]*Node, error) {
	var nodes []*Node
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
				if len(restFields) > 0 && strings.EqualFold(restFields[0], "equ") {
					expr := strings.Join(restFields[1:], " ")
					val, err := asm.parseConstant(expr)
					if err != nil {
						return nil, fmt.Errorf("line %d: invalid equ value for %s: %v", i+1, parsedLabel, err)
					}
					asm.symbols[strings.ToLower(parsedLabel)] = val
					continue
				}
				label = strings.ToLower(parsedLabel)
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
		if len(opFields) > 0 && strings.EqualFold(opFields[0], "equ") {
			expr := ""
			if len(opFields) > 1 {
				expr = strings.Join(opFields[1:], " ")
			}
			val, err := asm.parseConstant(expr)
			if err != nil {
				return nil, fmt.Errorf("line %d: invalid equ value for %s: %v", i+1, mnemonic, err)
			}
			asm.symbols[strings.ToLower(mnemonic)] = val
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
