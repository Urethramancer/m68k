package disassembler

import "fmt"

// decodeShiftRotateGeneric decodes ASL/ASR, LSL/LSR, ROXL/ROXR, and ROL/ROR
// instructions in both register and memory forms.
func decodeShiftRotateGeneric(op uint16, pc int, code []byte) (string, string, int) {
	mnBases := []string{"asr", "lsr", "roxr", "ror", "asl", "lsl", "roxl", "rol"}
	isLeft := (op & 0x0100) != 0

	// Memory shift/rotate form: 1110 0 tt d 11 eeeeee (always word-sized).
	if (op & 0x00C0) == 0x00C0 {
		if (op & 0x0800) != 0 {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
		ea := op & 0x3F
		if !isMemoryAlterableEA(ea) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
		opType := (op >> 9) & 3
		if isLeft {
			opType += 4
		}
		eaText, used := DecodeEA(ea, pc, code, 1)
		return mnBases[opType] + ".w", eaText, used
	}

	// Register shift/rotate form: 1110 ccc/r d sz i/r tt rrr
	opType := (op >> 3) & 3
	if isLeft {
		opType += 4
	}
	mn := mnBases[opType]

	switch (op >> 6) & 3 {
	case 0:
		mn += ".b"
	case 1:
		mn += ".w"
	case 2:
		mn += ".l"
	}

	// Bit 5 (0x0020): 1 = register count (Dx,Dy), 0 = immediate count (#imm,Dy).
	isRegForm := (op & 0x0020) != 0
	if isRegForm {
		cntReg := (op >> 9) & 7
		dstReg := op & 7
		return mn, fmt.Sprintf("d%d,d%d", cntReg, dstReg), 0
	}

	// Immediate count (bits 11–9, 0 means 8).
	cnt := (op >> 9) & 7
	if cnt == 0 {
		cnt = 8
	}
	dstReg := op & 7
	return mn, fmt.Sprintf("#%d,d%d", cnt, dstReg), 0
}
