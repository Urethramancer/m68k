// Package disassembler converts flat MC68000 big-endian machine code into
// readable assembly source. It performs control-flow analysis to separate code
// from data, emits labels for branch targets and subroutine entry points, and
// resolves PC-relative references to label names.
package disassembler

import (
	"encoding/binary"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/Urethramancer/m68k/cpu"
)

// LabelType defines the context of a label.
type LabelType int

const (
	// JumpTarget is for a simple branch (BRA, BNE, etc.).
	JumpTarget LabelType = iota
	// SubroutineEntry is for a JSR or BSR target.
	SubroutineEntry
)

// Instruction represents a single decoded instruction at a specific address.
type Instruction struct {
	Address  uint32
	Op       uint16
	Mnemonic string
	Operands string
	Size     uint32
	IsCode   bool // Flag to mark as reachable code
}

// Disassemble performs a robust, multi-stage disassembly.
func Disassemble(code []byte) (string, error) {
	if len(code) == 0 {
		return "", nil
	}

	// --- STAGE 1: Linear Sweep ---
	// Decode a candidate at every even address rather than advancing by the
	// decoded size. A speculative multiword decode in data must never hide a
	// real instruction that starts inside its span, because control flow may
	// legitimately target that address.
	instructions := make(map[uint32]*Instruction)
	for pc := 0; pc+1 < len(code); pc += 2 {
		addr := uint32(pc)
		op := binary.BigEndian.Uint16(code[pc:])
		extensions := code[pc+2:]
		mn, ops, used := decode(op, 0, extensions)
		inst := &Instruction{
			Address:  addr,
			Op:       op,
			Mnemonic: mn,
			Operands: ops,
			Size:     uint32(2 + used),
		}
		instructions[addr] = inst
	}

	// --- STAGE 2: Control Flow Analysis ---
	labelTargets := make(map[uint32]LabelType)
	q := newQueue()
	q.push(0)

	// Perform control-flow analysis to find label targets (best-effort).
	for {
		addr, ok := q.pop()
		if !ok {
			break
		}

		// Heuristic: if a long printable ASCII run starts right at addr, treat it as
		// data so text isn't decoded as instructions. Breaking on the first non-printable
		// byte ensures valid code preceding a string is never discarded.
		if int(addr) < len(code) {
			printables := 0
			maxScan := int(addr) + 32
			if maxScan > len(code) {
				maxScan = len(code)
			}
			for i := int(addr); i < maxScan; i++ {
				b := code[i]
				if b >= 32 && b <= 126 {
					printables++
				} else {
					break
				}
			}
			if printables >= 12 {
				continue
			}
		}

		inst, exists := instructions[addr]
		if !exists || isTruncatedOperands(inst.Operands) {
			continue
		}
		// Mark this instruction as reachable code.
		inst.IsCode = true

		if !isTerminal(inst.Mnemonic) {
			q.push(addr + inst.Size)
		}

		// Register any in-bounds PC-relative operand targets now so backward/self references
		// always have labels defined before Stage 3 emits them.
		registerPCRelativeTargets(inst.Mnemonic, inst.Operands, inst.Address, uint32(len(code)), labelTargets)

		isSubroutineCall := inst.Mnemonic == "jsr" || strings.HasPrefix(inst.Mnemonic, "bsr")
		isJump := inst.Mnemonic == "jmp"
		if isBranchMnemonic(inst.Mnemonic) || isSubroutineCall || isJump {
			offsetPC := inst.Address + 2
			var target int64 = -1

			if isBranchMnemonic(inst.Mnemonic) {
				if offset, ok := parseBranchOffsetOK(inst.Operands); ok {
					target = int64(offsetPC) + int64(offset)
				}
			} else if absAddr := parseAbsoluteAddress(inst.Operands); absAddr >= 0 {
				target = int64(absAddr)
			} else if pcDisp, ok := parsePCRelDisp(inst.Operands); ok {
				target = int64(offsetPC) + pcDisp
			}

			if target >= 0 && uint32(target) < uint32(len(code)) {
				targetAddr := uint32(target)
				if targetAddr%2 == 0 {
					q.push(targetAddr)
				}
				if isSubroutineCall {
					labelTargets[targetAddr] = SubroutineEntry
				} else if _, exists := labelTargets[targetAddr]; !exists {
					labelTargets[targetAddr] = JumpTarget
				}
			}
		}
	}

	// Prune label targets that cannot be emitted cleanly during Stage 3:
	// - addresses falling strictly inside a rendered multi-word code instruction,
	// - odd addresses inside data regions (splitting dc.b at an odd offset would
	//   trigger asm68's even-byte auto-padding and shift subsequent addresses).
	totalLen := uint32(len(code))
	validCodeStart := make(map[uint32]bool)
	interiorCode := make(map[uint32]bool)
	for scanPC := uint32(0); scanPC < totalLen; {
		inst, ok := instructions[scanPC]
		if !ok || !inst.IsCode {
			scanPC++
			continue
		}
		validCodeStart[scanPC] = true
		for off := uint32(1); off < inst.Size && scanPC+off < totalLen; off++ {
			interiorCode[scanPC+off] = true
		}
		scanPC += inst.Size
	}
	for addr := range labelTargets {
		if addr >= totalLen {
			delete(labelTargets, addr)
			continue
		}
		if interiorCode[addr] {
			delete(labelTargets, addr)
			continue
		}
		if !validCodeStart[addr] && addr%2 != 0 {
			delete(labelTargets, addr)
		}
	}

	// --- STAGE 3: Render Final Output ---
	var out strings.Builder
	pc := uint32(0)
	printedLabels := make(map[string]bool)

	for pc < totalLen {
		// If there's a label at this address, print it even if it's data.
		if labelType, exists := labelTargets[pc]; exists {
			ln := labelName(pc, labelType)
			if !printedLabels[ln] {
				fmt.Fprintf(&out, "%s:\n", ln)
				printedLabels[ln] = true
			}
		}

		// If the current address does not have a decoded instruction, or the
		// instruction isn't marked as reachable code, treat it as data.
		inst, exists := instructions[pc]
		if !exists || (exists && !inst.IsCode) {
			dataStart := pc
			dataEnd := dataStart
			for dataEnd < totalLen {
				if inst, exists := instructions[dataEnd]; exists && inst.IsCode {
					break
				}
				dataEnd++
			}
			// If any labelTargets fall inside this data range, split the data region
			// so labels can be emitted at their exact addresses. This preserves
			// layout while guaranteeing forward/backward label definitions exist.
			for {
				// Find the nearest label target within [dataStart+1, dataEnd)
				var splitAt uint32 = 0
				for addr := range labelTargets {
					if addr > dataStart && addr < dataEnd {
						if splitAt == 0 || addr < splitAt {
							splitAt = addr
						}
					}
				}
				if splitAt == 0 {
					// No labels inside the remaining data region, emit it and break.
					out.WriteString(analyzeAndFormatData(code[dataStart:dataEnd]))
					pc = dataEnd
					break
				}
				// Debug: report that we will split data at this label.
				// Emit data up to splitAt, then emit the label, then loop to handle
				// remaining data after the label.
				out.WriteString(analyzeAndFormatData(code[dataStart:splitAt]))
				lt := labelTargets[splitAt]
				ln := labelName(splitAt, lt)
				if !printedLabels[ln] {
					fmt.Fprintf(&out, "%s:\n", ln)
					printedLabels[ln] = true
				}
				// Advance dataStart to the label address and continue splitting.
				dataStart = splitAt
			}
			continue
		}

		// Collapse consecutive ori.b #0,d0 instructions (opcode $0000 $0000,
		// 4 bytes each) into ds.l / ds.w directives. These are decoded as
		// valid instructions but almost certainly represent zero-filled
		// storage (BSS-style), not real code.
		if inst.Mnemonic == "ori.b" && inst.Operands == "#0,d0" && inst.Size == 4 {
			count := uint32(0)
			scanPC := pc
			for scanPC+4 <= totalLen {
				si, ok := instructions[scanPC]
				if !ok || !si.IsCode || si.Mnemonic != "ori.b" || si.Operands != "#0,d0" || si.Size != 4 {
					break
				}
				// Verify all 4 bytes are genuinely zero (don't collapse 0x0000 0xFF00).
				if code[scanPC] != 0 || code[scanPC+1] != 0 || code[scanPC+2] != 0 || code[scanPC+3] != 0 {
					break
				}
				// Stop at label boundaries (including interior offsets) so labels remain addressable.
				if count > 0 {
					hasInteriorLabel := false
					for off := uint32(0); off < 4; off++ {
						if _, hasLabel := labelTargets[scanPC+off]; hasLabel {
							hasInteriorLabel = true
							break
						}
					}
					if hasInteriorLabel {
						break
					}
				}
				count++
				scanPC += si.Size
			}
			if count >= 2 {
				totalBytes := count * 4
				out.WriteString(formatZeroRun(int(totalBytes)))
				pc = scanPC
				continue
			}
		}

		// Get the instruction and print it.
		mnemonic := inst.Mnemonic
		finalOperands := inst.Operands
		if isBranchMnemonic(mnemonic) || mnemonic == "jsr" || mnemonic == "jmp" {
			offsetPC := inst.Address + 2
			var target int64 = -1
			isDbcc := strings.HasPrefix(mnemonic, "db")
			isBranch := isBranchMnemonic(mnemonic)
			if isBranch {
				if offset, ok := parseBranchOffsetOK(inst.Operands); ok {
					target = int64(offsetPC) + int64(offset)
				}
			} else if !strings.HasSuffix(strings.ToLower(inst.Operands), ".w") {
				// Preserve absolute short ($xxxx.w) on jmp/jsr so reassembly doesn't
				// expand a 4-byte instruction to 6-byte absolute long.
				if absAddr := parseAbsoluteAddress(inst.Operands); absAddr >= 0 {
					target = int64(absAddr)
				}
			}
			resolvedLabel := false
			if target >= 0 && uint32(target) < totalLen {
				targetAddr := uint32(target)
				if labelType, exists := labelTargets[targetAddr]; exists {
					resolvedLabel = true
					lbl := labelName(targetAddr, labelType)
					if isDbcc {
						// DBcc has "Dn,disp" — preserve the register, replace the displacement.
						if comma := strings.IndexByte(inst.Operands, ','); comma >= 0 {
							finalOperands = inst.Operands[:comma+1] + lbl
						} else {
							finalOperands = lbl
						}
					} else {
						finalOperands = lbl
						if isBranch && inst.Size == 2 && !strings.Contains(mnemonic, ".") {
							mnemonic += ".s"
						}
					}
					// If the target is the current PC, emit the label now so the
					// assembler will see it when re-parsing this disassembly.
					if targetAddr == pc {
						ln := labelName(pc, labelType)
						if !printedLabels[ln] {
							fmt.Fprintf(&out, "%s:\n", ln)
							printedLabels[ln] = true
						}
					}
				}
			}
			// Branches/DBcc whose target is out of bounds or mid-instruction cannot
			// be expressed with a label; emit raw words so reassembly stays exact.
			if isBranch && !resolvedLabel {
				writeRawWords(&out, code[pc:pc+inst.Size])
				pc += inst.Size
				continue
			}
		}

		// Resolve PC-relative operands to labels.
		finalOperands = resolvePCRelativeOperands(mnemonic, finalOperands, inst.Address, totalLen, labelTargets)

		// Normalize some operand forms for assembly compatibility. The decode
		// routines return canonical forms used by unit tests; however the
		// assembler parser is picky about certain EA syntaxes (notably MOVEP).
		// Apply a final normalization pass just before printing to maximize
		// round-trip success while keeping Decode outputs unchanged.
		if strings.HasPrefix(mnemonic, "movep") {
			finalOperands = normalizeMovepForAssembly(finalOperands)
		}
		if finalOperands != "" {
			fmt.Fprintf(&out, "    %-8s %s\n", mnemonic, finalOperands)
		} else {
			fmt.Fprintf(&out, "    %s\n", mnemonic)
		}

		// Advance PC by the size of this single instruction.
		pc += inst.Size
	}

	// Emit any label targets that lie at or beyond the rendered range in sorted order.
	var trailing []uint32
	for addr := range labelTargets {
		if addr >= totalLen {
			trailing = append(trailing, addr)
		}
	}
	sort.Slice(trailing, func(i, j int) bool { return trailing[i] < trailing[j] })
	for _, addr := range trailing {
		ln := labelName(addr, labelTargets[addr])
		if !printedLabels[ln] {
			fmt.Fprintf(&out, "%s:\n", ln)
			printedLabels[ln] = true
		}
	}

	return out.String(), nil
}

// DisassembleFile reads a flat binary file and returns its disassembly. It is
// a convenience wrapper around Disassemble.
func DisassembleFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return Disassemble(data)
}

// isTerminal checks if an instruction unconditionally stops linear execution.
func isTerminal(mn string) bool {
	return mn == "rts" || mn == "rte" || mn == "rtr" || mn == "jmp" || mn == "illegal" || mn == "dc.w" || strings.HasPrefix(mn, "bra")
}

// decode returns mnemonic, operand string, and number of extra bytes consumed.
func decode(op uint16, pc int, code []byte) (string, string, int) {
	// Handle dense 0x4E00 opcode space first with specific, ordered checks
	if (op & 0xFF00) == 0x4E00 {
		if (op & 0xFFF0) == cpu.OPMOVEToUSP {
			return decodeMoveSystemRegister(op, pc, code)
		}
		switch op {
		case cpu.OPNOP:
			return "nop", "", 0
		case cpu.OPRTS:
			return "rts", "", 0
		case cpu.OPRTR:
			return "rtr", "", 0
		case cpu.OPRTE:
			return "rte", "", 0
		case cpu.OPRESET:
			return "reset", "", 0
		case cpu.OPTRAPV:
			return "trapv", "", 0
		case cpu.OPSTOP:
			imm, used := readImmediateBySize(code, pc, 1)
			return "stop", imm, used
		}
		if (op & 0xFFF8) == cpu.OPLINK {
			reg := op & 7
			if pc+2 > len(code) {
				return "link", fmt.Sprintf("a%d,#<trunc>", reg), 0
			}
			disp := int16(binary.BigEndian.Uint16(code[pc:]))
			return "link", fmt.Sprintf("a%d,#%d", reg, disp), 2
		}
		if (op & 0xFFF8) == cpu.OPUNLK {
			reg := op & 7
			return "unlk", fmt.Sprintf("a%d", reg), 0
		}
		if (op & 0xFFF0) == cpu.OPTRAP {
			vec := op & 0xF
			return "trap", fmt.Sprintf("#%d", vec), 0
		}
		if (op & 0xFFC0) == cpu.OPJSR {
			return decodeJmpJsr(op, pc, code)
		}
		if (op & 0xFFC0) == cpu.OPJMP {
			return decodeJmpJsr(op, pc, code)
		}
	}

	switch op {
	case cpu.OPILLEGAL:
		return "illegal", "", 0
	case cpu.OPANDItoCCR, cpu.OPORItoCCR, cpu.OPEORItoCCR,
		cpu.OPANDItoSR, cpu.OPORItoSR, cpu.OPEORItoSR:
		return decodeImmediateToSystemRegister(op, pc, code)
	}

	if (op & 0xF138) == 0x0108 {
		return decodeMovep(op, pc, code)
	}

	if (op&0xFF00) == cpu.OPORI ||
		(op&0xFF00) == cpu.OPANDI ||
		(op&0xFF00) == cpu.OPSUBI ||
		(op&0xFF00) == cpu.OPADDI ||
		(op&0xFF00) == cpu.OPEORI ||
		(op&0xFF00) == cpu.OPCMPI {
		return decodeImmediateLogical(op, pc, code)
	}

	if (op & 0xFF00) == 0x0800 {
		return decodeBitManipulation(op, pc, code)
	}
	if (op&0xF000) == 0 && (op&0x0100) != 0 {
		return decodeBitManipulation(op, pc, code)
	}

	hi := op & 0xF000
	switch {
	case (op & 0xF0F8) == cpu.OPDBcc:
		return decodeDbcc(op, pc, code)
	case (op & 0xF0C0) == cpu.OPScc:
		return decodeScc(op, pc, code)
	case hi == cpu.OPMOVEQ && (op&0x0100) == 0:
		reg := (op >> 9) & 7
		imm8 := int8(op & 0xFF)
		return "moveq", fmt.Sprintf("#%d,d%d", imm8, reg), 0
	case (op & 0xC000) == cpu.OPMOVE:
		return decodeMoveGeneral(op, pc, code)
	case hi == cpu.OPBRA:
		return decodeBranch(op, code, pc)
	case hi == cpu.OPADDQ:
		imm := int((op >> 9) & 7)
		if imm == 0 {
			imm = 8
		}
		size := (op >> 6) & 3
		ea := op & 0x3F
		if size == 3 || !isAlterableEA(ea) || (size == 0 && ((ea>>3)&7) == 1) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
		sizeStr := SizeSuffix(size)
		eaText, used := DecodeEA(ea, pc, code, size)
		if (op & 0x0100) != 0 {
			return "subq" + sizeStr, fmt.Sprintf("#%d,%s", imm, eaText), used
		}
		return "addq" + sizeStr, fmt.Sprintf("#%d,%s", imm, eaText), used
	case (op & 0xF000) == cpu.OPAND:
		if (op & 0xF1F0) == 0xC100 {
			return decodeBcd(op)
		}
		if (op & 0xF100) == 0xC100 {
			opmode := (op >> 3) & 0x1F
			if opmode == 0b01000 || opmode == 0b01001 || opmode == 0b10001 {
				return decodeExg(op)
			}
		}
		if (op & 0x00C0) == 0x00C0 {
			return decodeMulDiv(op, pc, code)
		}
		return decodeLogical(op, pc, code)
	case (op & 0xF000) == cpu.OPOR:
		if (op & 0xF1F0) == 0x8100 {
			return decodeBcd(op)
		}
		if (op & 0x00C0) == 0x00C0 {
			return decodeMulDiv(op, pc, code)
		}
		return decodeLogical(op, pc, code)
	case (op & 0xF000) == 0xD000:
		if (op&0x0130) == 0x0100 && (op&0x00C0) != 0x00C0 {
			return decodeAddxSubx(op, pc, code)
		}
		return decodeAdd(op, pc, code)
	case (op & 0xF000) == 0x9000:
		if (op&0x0130) == 0x0100 && (op&0x00C0) != 0x00C0 {
			return decodeAddxSubx(op, pc, code)
		}
		return decodeSub(op, pc, code)
	case (op & 0xF000) == 0xB000:
		if (op&0xF138) == 0xB108 && (op&0x00C0) != 0x00C0 {
			return decodeCmpm(op)
		}
		return decodeCmp(op, pc, code)
	case (op & 0xFFC0) == cpu.OPMOVEFromSR,
		(op & 0xFFC0) == cpu.OPMOVEToCCR,
		(op & 0xFFC0) == cpu.OPMOVEToSR:
		return decodeMoveSystemRegister(op, pc, code)
	case (op & 0xFF00) == cpu.OPNEGX,
		(op & 0xFF00) == cpu.OPCLR,
		(op & 0xFF00) == cpu.OPNEG,
		(op & 0xFF00) == cpu.OPNOT:
		return decodeSingleOperand(op, pc, code)
	case (op & 0xFFC0) == cpu.OPTAS:
		return decodeTas(op, pc, code)
	case (op&0xFF00) == cpu.OPTST && (op&0xFFC0) != 0x4AC0:
		return decodeSingleOperand(op, pc, code)
	case (op & 0xFFC0) == cpu.OPNBCD:
		return decodeSingleOperand(op, pc, code)
	case (op&0xFFF8) == 0x4880 || (op&0xFFF8) == 0x48C0:
		return decodeSingleOperand(op, pc, code)
	case (op & 0xFFF8) == cpu.OPSWAP:
		return decodeSwap(op)
	case (op & 0xFB80) == 0x4880:
		return decodeMovem(op, pc, code)
	case hi == cpu.OPShiftRotateBase:
		return decodeShiftRotateGeneric(op, pc, code)
	case (op & 0xFFC0) == cpu.OPPEA:
		ea := op & 0x3F
		if !isControlEA(ea) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
		ops, used := DecodeEA(ea, pc, code, 1)
		return "pea", ops, used
	case (op & 0xF1C0) == cpu.OPCHK:
		return decodeChk(op, pc, code)
	case (op & 0xF1C0) == cpu.OPLEA:
		reg := (op >> 9) & 7
		ea := op & 0x3F
		if !isControlEA(ea) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
		ops, used := DecodeEA(ea, pc, code, 0)
		return "lea", fmt.Sprintf("%s,a%d", ops, reg), used
	}

	return "dc.w", fmt.Sprintf("0x%04x", op), 0
}

// addrQueue is a simple worklist queue for addresses to decode.
type addrQueue struct {
	items []uint32
	seen  map[uint32]bool
}

func newQueue() *addrQueue {
	return &addrQueue{seen: make(map[uint32]bool)}
}

func (q *addrQueue) push(addr uint32) {
	if addr%2 != 0 {
		return
	}
	if !q.seen[addr] {
		q.items = append(q.items, addr)
		q.seen[addr] = true
	}
}

func (q *addrQueue) pop() (uint32, bool) {
	if len(q.items) == 0 {
		return 0, false
	}
	a := q.items[0]
	q.items = q.items[1:]
	return a, true
}

// isTruncatedOperands reports whether decoded operand text contains truncation
// placeholders emitted when an instruction's extension words are cut off at EOF.
func isTruncatedOperands(ops string) bool {
	return ops == "?" ||
		strings.Contains(ops, "<trunc>") ||
		strings.Contains(ops, ",?") ||
		strings.Contains(ops, "(?")
}

// writeRawWords emits a sequence of big-endian 16-bit words as a dc.w directive.
func writeRawWords(sb *strings.Builder, data []byte) {
	if len(data) < 2 {
		sb.WriteString(formatHexBytes(data))
		return
	}
	sb.WriteString("    dc.w    ")
	for i := 0; i+1 < len(data); i += 2 {
		if i > 0 {
			sb.WriteByte(',')
		}
		fmt.Fprintf(sb, "$%04x", binary.BigEndian.Uint16(data[i:]))
	}
	sb.WriteByte('\n')
}
