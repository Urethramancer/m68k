package disassembler

import "fmt"

// CMP / CMPA / EOR
func decodeCmp(op uint16, pc int, code []byte) (string, string, int) {
	opmode := (op >> 6) & 7
	reg := (op >> 9) & 7
	ea := op & 0x3F

	// Check CMPA.W (opmode=3) and CMPA.L (opmode=7) first, since CMPA.L has bit 8 set.
	if opmode == 3 || opmode == 7 {
		if !isValidEA(ea) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
		var size uint16 = 1
		sizeStr := ".w"
		if opmode == 7 {
			size = 2
			sizeStr = ".l"
		}
		eaText, used := DecodeEA(ea, pc, code, size)
		return "cmpa" + sizeStr, fmt.Sprintf("%s,a%d", eaText, reg), used
	}

	// Bit 8 (0x0100) with opmode 4, 5, 6 is EOR Dn,<ea>.
	if (op & 0x0100) != 0 {
		if !isDataAlterableEA(ea) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
		var size uint16
		var sizeStr string
		switch opmode {
		case 4: // 100
			size = 0
			sizeStr = ".b"
		case 5: // 101
			size = 1
			sizeStr = ".w"
		case 6: // 110
			size = 2
			sizeStr = ".l"
		default:
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
		eaText, used := DecodeEA(ea, pc, code, size)
		return "eor" + sizeStr, fmt.Sprintf("d%d,%s", reg, eaText), used
	}

	// Standard CMP <ea>,Dn (opmode 0, 1, 2).
	size := opmode
	if !isValidEA(ea) || (size == 0 && ((ea>>3)&7) == 1) {
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}
	sizeStr := SizeSuffix(size)
	eaText, used := DecodeEA(ea, pc, code, size)
	return "cmp" + sizeStr, fmt.Sprintf("%s,d%d", eaText, reg), used
}

// decodeChk decodes the CHK instruction.
func decodeChk(op uint16, pc int, code []byte) (string, string, int) {
	reg := (op >> 9) & 7
	ea := op & 0x3F
	if !isDataEA(ea) {
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}
	// Size is always .w for CHK on MC68000
	eaText, used := DecodeEA(ea, pc, code, 1)
	return "chk.w", fmt.Sprintf("%s,d%d", eaText, reg), used
}

// decodeCmpm decodes the CMPM (Compare Memory) instruction.
// Format: CMPM (Ay)+,(Ax)+
func decodeCmpm(op uint16) (string, string, int) {
	sizeField := (op >> 6) & 3
	sizeStr := SizeSuffix(sizeField)

	regX := (op >> 9) & 7 // Ax
	regY := op & 7        // Ay

	return "cmpm" + sizeStr, fmt.Sprintf("(a%d)+,(a%d)+", regY, regX), 0
}

// decodeTas decodes the TAS (Test and Set) instruction.
// The opcode format is 0100 1010 11 <ea>.
// TAS is always byte-sized and the <ea> cannot be an address register direct,
// PC-relative, or immediate mode.
func decodeTas(op uint16, pc int, code []byte) (string, string, int) {
	// The size is implicitly byte.
	ea := op & 0x3F
	if !isDataAlterableEA(ea) {
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}
	eaText, used := DecodeEA(ea, pc, code, 0)
	return "tas", eaText, used
}
