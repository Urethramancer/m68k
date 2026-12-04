package assembler

import (
	"fmt"
	"math/bits"

	"github.com/Urethramancer/m68k/cpu"
)

//
// Size-bit lookup tables
//

var (
	commonSizeBits = map[cpu.Size]uint16{
		cpu.SizeByte: 0x0000,
		cpu.SizeWord: 0x0040,
		cpu.SizeLong: 0x0080,
	}

	// SizeBits is for dual-operand instructions (ADD, SUB, OR, AND, etc.)
	SizeBits = commonSizeBits
	// SizeBitsSingleOp is for single-operand instructions (CLR, NEG, NOT, etc.)
	SizeBitsSingleOp = commonSizeBits

	// SizeBitsAddr is for ADDA, SUBA, CMPA (address arithmetic)
	SizeBitsAddr = map[cpu.Size]uint16{
		cpu.SizeWord: 0x00C0,
		cpu.SizeLong: 0x01C0,
	}
)

// setOpwordSize applies the size field to an opcode
func setOpwordSize(opword uint16, size cpu.Size, sizeMap map[cpu.Size]uint16) (uint16, error) {
	if size == cpu.SizeInvalid {
		size = cpu.SizeWord
	}
	bits, ok := sizeMap[size]
	if !ok {
		return 0, fmt.Errorf("unsupported size for this instruction")
	}
	return opword | bits, nil
}

// encodeEA converts an operand into its 6-bit EA field and any necessary extension words.
// It requires the instruction size to correctly handle immediate values.
// Note: parseConstant accepts single-quoted character literals (with simple escapes) and numeric
// formats like $hex, 0xhex, %binary. Passing op.Raw may include a leading '#'; parseConstant will
// strip it as needed.
func (asm *assembler) encodeEA(op Operand, size cpu.Size) (uint16, []uint16, error) {
	var word uint16
	var exts []uint16

	switch op.Mode {
	case cpu.ModeData: // Dn
		word = (cpu.ModeData << 3) | op.Register

	case cpu.ModeAddr: // An
		word = (cpu.ModeAddr << 3) | op.Register

	case cpu.ModeAddrInd: // (An)
		word = (cpu.ModeAddrInd << 3) | op.Register

	case cpu.ModeAddrPostInc: // (An)+
		word = (cpu.ModeAddrPostInc << 3) | op.Register

	case cpu.ModeAddrPreDec: // -(An)
		word = (cpu.ModeAddrPreDec << 3) | op.Register

	case cpu.ModeAddrDisp: // (d16,An)
		word = (cpu.ModeAddrDisp << 3) | op.Register
		exts = append(exts, op.ExtensionWords...)

	case cpu.ModeAddrIndex: // (d8,An,Xn)
		word = (cpu.ModeAddrIndex << 3) | op.Register
		exts = append(exts, op.ExtensionWords...)

	case cpu.ModeOther:
		switch op.Register {
		case cpu.ModeAbsShort: // (xxx).W
			word = (cpu.ModeOther << 3) | cpu.ModeAbsShort
			exts = append(exts, op.ExtensionWords...)

		case cpu.ModeAbsLong: // (xxx).L
			word = (cpu.ModeOther << 3) | cpu.ModeAbsLong
			exts = append(exts, op.ExtensionWords...)

		case cpu.ModePCRelative: // (d16,PC)
			word = (cpu.ModeOther << 3) | cpu.ModePCRelative
			exts = append(exts, op.ExtensionWords...)

		case cpu.RegPCIndex: // (d8,PC,Xn)
			// PC-index EA encoding uses mode=7 (ModeOther) and reg=3 -> 0b111_011
			const eaPCIndex uint16 = (cpu.ModeOther << 3) | 3
			word = eaPCIndex
			exts = append(exts, op.ExtensionWords...)

		case cpu.ModeImmediate: // #<data>
			word = (cpu.ModeOther << 3) | cpu.ModeImmediate
			val, err := asm.parseConstant(op.Raw)
			if err != nil {
				return 0, nil, fmt.Errorf("can't parse immediate value '%s': %w", op.Raw, err)
			}
			exts = append(exts, encodeImmediateWords(val, size)...)

		default:
			return 0, nil, fmt.Errorf("invalid ModeOther subtype: %d", op.Register)
		}

	default:
		return 0, nil, fmt.Errorf("unsupported addressing mode: %d", op.Mode)
	}

	return word, exts, nil
}

// encodeImmediateWords encodes an immediate constant as 1 or 2 extension words
// according to the MC68000 operation size.
func encodeImmediateWords(val int64, size cpu.Size) []uint16 {
	switch size {
	case cpu.SizeByte:
		return []uint16{uint16(val & 0xFF)}
	case cpu.SizeLong:
		return []uint16{uint16(val >> 16), uint16(val)}
	default:
		return []uint16{uint16(val)}
	}
}

// reverseMovemMask reverses all 16 bits of a MOVEM register mask for pre-decrement
// addressing: bit 15 = D0 ... bit 8 = D7, bit 7 = A0 ... bit 0 = A7.
func reverseMovemMask(mask uint16) uint16 {
	return bits.Reverse16(mask)
}

// isAlterableEA reports whether op is an alterable addressing mode on MC68000
// (Dn, An, (An), (An)+, -(An), (d16,An), (d8,An,Xn), (xxx).W, (xxx).L).
func isAlterableEA(op Operand) bool {
	return op.Mode == cpu.ModeAddr || isDataAlterableEA(op)
}

// isDataAlterableEA reports whether op is a data alterable addressing mode on MC68000
// (Dn, (An), (An)+, -(An), (d16,An), (d8,An,Xn), (xxx).W, (xxx).L).
func isDataAlterableEA(op Operand) bool {
	switch op.Mode {
	case cpu.ModeData, cpu.ModeAddrInd, cpu.ModeAddrPostInc, cpu.ModeAddrPreDec, cpu.ModeAddrDisp, cpu.ModeAddrIndex:
		return true
	case cpu.ModeOther:
		return op.Register == cpu.ModeAbsShort || op.Register == cpu.ModeAbsLong
	default:
		return false
	}
}

// isMemoryAlterableEA reports whether op is a memory alterable addressing mode on MC68000
// ((An), (An)+, -(An), (d16,An), (d8,An,Xn), (xxx).W, (xxx).L).
func isMemoryAlterableEA(op Operand) bool {
	return op.Mode != cpu.ModeData && isDataAlterableEA(op)
}

// isControlEA reports whether op is a control addressing mode on MC68000
// ((An), (d16,An), (d8,An,Xn), (xxx).W, (xxx).L, (d16,PC), (d8,PC,Xn)).
func isControlEA(op Operand) bool {
	switch op.Mode {
	case cpu.ModeAddrInd, cpu.ModeAddrDisp, cpu.ModeAddrIndex:
		return true
	case cpu.ModeOther:
		return op.Register == cpu.ModeAbsShort || op.Register == cpu.ModeAbsLong ||
			op.Register == cpu.ModePCRelative || op.Register == cpu.RegPCIndex
	default:
		return false
	}
}
