package disassembler

import (
	"fmt"

	"github.com/Urethramancer/m68k/cpu"
)

func decodeAdd(op uint16, pc int, code []byte) (string, string, int) {
	reg := (op >> 9) & 7
	ea := op & 0x3F

	// ADDA.W (opmode=011, bits 8..6=0x00C0) and ADDA.L (opmode=111, bits 8..6=0x01C0).
	if (op & 0x00C0) == 0x00C0 {
		if !isValidEA(ea) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
		var eaSize uint16 = 1
		sizeStr := ".w"
		if (op & 0x0100) != 0 {
			eaSize = 2
			sizeStr = ".l"
		}
		eaText, used := DecodeEA(ea, pc, code, eaSize)
		return "adda" + sizeStr, fmt.Sprintf("%s,a%d", eaText, reg), used
	}

	size := (op >> 6) & 3
	sizeStr := SizeSuffix(size)
	dir := (op & 0x0100) != 0 // 0 = EA -> Dn, 1 = Dn -> EA
	if dir {
		if !isMemoryAlterableEA(ea) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
	} else if !isValidEA(ea) || (size == 0 && ((ea>>3)&7) == 1) {
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}
	eaText, used := DecodeEA(ea, pc, code, size)

	if dir {
		return "add" + sizeStr, fmt.Sprintf("d%d,%s", reg, eaText), used
	}
	return "add" + sizeStr, fmt.Sprintf("%s,d%d", eaText, reg), used
}

func decodeSub(op uint16, pc int, code []byte) (string, string, int) {
	reg := (op >> 9) & 7
	ea := op & 0x3F

	// SUBA.W (opmode=011) and SUBA.L (opmode=111).
	if (op & 0x00C0) == 0x00C0 {
		if !isValidEA(ea) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
		var eaSize uint16 = 1
		sizeStr := ".w"
		if (op & 0x0100) != 0 {
			eaSize = 2
			sizeStr = ".l"
		}
		eaText, used := DecodeEA(ea, pc, code, eaSize)
		return "suba" + sizeStr, fmt.Sprintf("%s,a%d", eaText, reg), used
	}

	size := (op >> 6) & 3
	sizeStr := SizeSuffix(size)
	dir := (op & 0x0100) != 0 // 0 = EA -> Dn, 1 = Dn -> EA
	if dir {
		if !isMemoryAlterableEA(ea) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
	} else if !isValidEA(ea) || (size == 0 && ((ea>>3)&7) == 1) {
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}
	eaText, used := DecodeEA(ea, pc, code, size)

	if dir {
		return "sub" + sizeStr, fmt.Sprintf("d%d,%s", reg, eaText), used
	}
	return "sub" + sizeStr, fmt.Sprintf("%s,d%d", eaText, reg), used
}

func decodeAddxSubx(op uint16, pc int, code []byte) (string, string, int) {
	var base string
	switch op & 0xF100 {
	case cpu.OPADDX:
		base = "addx"
	case cpu.OPSUBX:
		base = "subx"
	default:
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}

	sizeBits := (op >> 6) & 0x3
	if sizeBits == 3 {
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}
	mn := base + SizeSuffix(sizeBits)

	src := op & 7
	dst := (op >> 9) & 7
	rm := (op >> 3) & 1

	if rm == 0 {
		return mn, fmt.Sprintf("d%d,d%d", src, dst), 0
	}
	return mn, fmt.Sprintf("-(a%d),-(a%d)", src, dst), 0
}

// decodeBcd decodes ABCD and SBCD instructions.
func decodeBcd(op uint16) (string, string, int) {
	mn := "abcd"
	if (op & 0xF000) == 0x8000 {
		mn = "sbcd"
	}
	src := op & 7
	dst := (op >> 9) & 7
	if (op & 0x0008) != 0 {
		return mn, fmt.Sprintf("-(a%d),-(a%d)", src, dst), 0
	}
	return mn, fmt.Sprintf("d%d,d%d", src, dst), 0
}

// decodeMulDiv decodes MULS, MULU, DIVS, DIVU.
func decodeMulDiv(op uint16, pc int, code []byte) (string, string, int) {
	var mn string
	isSigned := (op & 0x0100) != 0
	switch op & 0xF000 {
	case cpu.OPAND: // 0xC000
		if isSigned {
			mn = "muls.w"
		} else {
			mn = "mulu.w"
		}
	case cpu.OPOR: // 0x8000
		if isSigned {
			mn = "divs.w"
		} else {
			mn = "divu.w"
		}
	default:
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}

	reg := (op >> 9) & 7
	ea := op & 0x3F
	if !isDataEA(ea) {
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}
	// These instructions are always word-sized for the source operand.
	eaText, used := DecodeEA(ea, pc, code, 1) // size=1 for word

	return mn, fmt.Sprintf("%s,d%d", eaText, reg), used
}
