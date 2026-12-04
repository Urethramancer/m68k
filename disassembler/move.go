package disassembler

import (
	"encoding/binary"
	"fmt"
	"math/bits"

	"github.com/Urethramancer/m68k/cpu"
)

// decodeMoveGeneral decodes MOVE and MOVEA instructions.
func decodeMoveGeneral(op uint16, pc int, code []byte) (string, string, int) {
	sizeBits := (op >> 12) & 0x3
	dstMode := (op >> 6) & 0x7
	var mn string
	var eaSize uint16
	switch sizeBits {
	case 1:
		if dstMode == 1 {
			// MOVEA.B is illegal on MC68000.
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
		mn = "move.b"
		eaSize = 0
	case 2:
		mn = "move.l"
		eaSize = 2
	case 3:
		mn = "move.w"
		eaSize = 1
	default:
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}

	srcEA := uint16(((op>>3)&0x7)<<3) | uint16(op&0x7)
	dstEA := uint16(((op>>6)&0x7)<<3) | uint16((op>>9)&0x7)
	if !isValidEA(srcEA) || (sizeBits == 1 && ((srcEA>>3)&7) == 1) {
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}
	if dstMode != 1 && !isDataAlterableEA(dstEA) {
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}
	srcText, cons1 := DecodeEA(srcEA, pc, code, eaSize)
	dstText, cons2 := DecodeEA(dstEA, pc+cons1, code, eaSize)

	if dstMode == 1 {
		if sizeBits == 2 {
			mn = "movea.l"
		} else {
			mn = "movea.w"
		}
	}
	return mn, fmt.Sprintf("%s,%s", srcText, dstText), cons1 + cons2
}

// decodeMovem decodes MOVEM (Move Multiple Registers) instructions.
func decodeMovem(op uint16, pc int, code []byte) (string, string, int) {
	isLoad := (op & 0x0400) != 0
	size := ".w"
	if (op & 0x0040) != 0 {
		size = ".l"
	}

	ea := op & 0x3F
	if isLoad {
		if !isMovemLoadEA(ea) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
	} else {
		if !isMovemStoreEA(ea) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
	}
	if pc+2 > len(code) {
		return "movem" + size, "?", 0
	}
	mask := binary.BigEndian.Uint16(code[pc:])
	if mask == 0 {
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}
	// Register-to-memory MOVEM with predecrement -(An) stores a bit-reversed mask.
	if !isLoad && ((ea>>3)&7) == 4 {
		mask = bits.Reverse16(mask)
	}

	eaText, used := DecodeEA(ea, pc+2, code, 0)
	regList := movemMaskToList(mask)

	if isLoad {
		// Memory → Registers: movem <ea>,<reglist>
		return "movem" + size, fmt.Sprintf("%s,%s", eaText, regList), used + 2
	}
	// Registers → Memory: movem <reglist>,<ea>
	return "movem" + size, fmt.Sprintf("%s,%s", regList, eaText), used + 2
}

// decodeMovep decodes the MOVEP (Move Peripheral) instruction.
func decodeMovep(op uint16, pc int, code []byte) (string, string, int) {
	dataReg, addrReg := (op>>9)&7, op&7
	opmode := (op >> 6) & 7

	var sizeStr string
	var isMemToReg bool
	switch opmode {
	case 4:
		sizeStr, isMemToReg = ".w", true
	case 5:
		sizeStr, isMemToReg = ".l", true
	case 6:
		sizeStr, isMemToReg = ".w", false
	case 7:
		sizeStr, isMemToReg = ".l", false
	default:
		return "dc.w", fmt.Sprintf("0x%04x", op), 0
	}

	if pc+2 > len(code) {
		return "movep" + sizeStr, "?", 0
	}
	disp := int16(binary.BigEndian.Uint16(code[pc:]))

	var ops string
	if isMemToReg {
		ops = fmt.Sprintf("(%s,a%d),d%d", formatDisp16(disp), addrReg, dataReg)
	} else {
		ops = fmt.Sprintf("d%d,(%s,a%d)", dataReg, formatDisp16(disp), addrReg)
	}
	return "movep" + sizeStr, ops, 2
}

// decodeMoveSystemRegister handles MOVE to/from SR, CCR, and USP.
func decodeMoveSystemRegister(op uint16, pc int, code []byte) (string, string, int) {
	if (op & 0xFFF0) == cpu.OPMOVEToUSP {
		reg := op & 7
		if (op & 0x0008) != 0 {
			return "move.l", fmt.Sprintf("usp,a%d", reg), 0
		}
		return "move.l", fmt.Sprintf("a%d,usp", reg), 0
	}

	ea := op & 0x3F
	switch op & 0xFFC0 {
	case cpu.OPMOVEFromSR:
		if !isDataAlterableEA(ea) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
		eaText, used := DecodeEA(ea, pc, code, 1)
		return "move", fmt.Sprintf("sr,%s", eaText), used
	case cpu.OPMOVEToCCR:
		if !isDataEA(ea) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
		eaText, used := DecodeEA(ea, pc, code, 1)
		return "move", fmt.Sprintf("%s,ccr", eaText), used
	case cpu.OPMOVEToSR:
		if !isDataEA(ea) {
			return "dc.w", fmt.Sprintf("0x%04x", op), 0
		}
		eaText, used := DecodeEA(ea, pc, code, 1)
		return "move", fmt.Sprintf("%s,sr", eaText), used
	}
	return "dc.w", fmt.Sprintf("0x%04x", op), 0
}
