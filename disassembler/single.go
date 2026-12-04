package disassembler

import "fmt"

// decodeSingleOperand decodes NEG, NEGX, NOT, CLR, NBCD, TST, SWAP, EXT.
// It handles opcodes in the 0x4000-0x4FFF range.
func decodeSingleOperand(op uint16, pc int, code []byte) (string, string, int) {
	// Instruction type is determined by bits 11-8
	opType := (op >> 8) & 0xF
	var mn string

	switch opType {
	case 0: // NEGX
		mn = "negx"
	case 2: // CLR
		mn = "clr"
	case 4: // NEG
		mn = "neg"
	case 6: // NOT
		mn = "not"
	case 8: // NBCD or EXT
		if (op & 0x00F8) == 0x0080 { // EXT.w
			reg := op & 7
			return "ext.w", fmt.Sprintf("d%d", reg), 0
		}
		if (op & 0x00F8) == 0x00C0 { // EXT.l
			reg := op & 7
			return "ext.l", fmt.Sprintf("d%d", reg), 0
		}
		if (op & 0x00C0) == 0x0000 { // NBCD
			ea := op & 0x3F
			if !isDataAlterableEA(ea) {
				return "dc.w", fmt.Sprintf("0x%04x", op), 0
			}
			eaText, used := DecodeEA(ea, pc, code, 0)
			return "nbcd", eaText, used
		}
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	case 0xA: // TST
		mn = "tst"
	default:
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}

	sizeField := (op >> 6) & 3
	if sizeField == 3 {
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}
	ea := op & 0x3F
	if !isDataAlterableEA(ea) {
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}
	sizeStr := SizeSuffix(sizeField)
	eaText, used := DecodeEA(ea, pc, code, sizeField)

	return mn + sizeStr, eaText, used
}

// decodeSwap handles the SWAP instruction.
func decodeSwap(op uint16) (string, string, int) {
	reg := op & 7
	return "swap", fmt.Sprintf("d%d", reg), 0
}
