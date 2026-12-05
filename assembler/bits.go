package assembler

import (
	"fmt"
	"strings"

	"github.com/Urethramancer/m68k/cpu"
)

//
// Bitwise Instruction Tables
//

// ShiftRotateType contains shift/rotate register-form opcode type bits (added to base opcode).
var ShiftRotateType = map[string]uint16{
	"asr": 0x0000, "asl": 0x0100,
	"lsr": 0x0008, "lsl": 0x0108,
	"roxr": 0x0010, "roxl": 0x0110,
	"ror": 0x0018, "rol": 0x0118,
}

// shiftRotateMemType contains shift/rotate memory-form opcode type bits (bits 10–8).
var shiftRotateMemType = map[string]uint16{
	"asr": 0x0000, "asl": 0x0100,
	"lsr": 0x0200, "lsl": 0x0300,
	"roxr": 0x0400, "roxl": 0x0500,
	"ror": 0x0600, "rol": 0x0700,
}

// BitwiseSize contains size bits for shift/rotate register forms.
var BitwiseSize = map[cpu.Size]uint16{
	cpu.SizeByte: 0x0000,
	cpu.SizeWord: 0x0040,
	cpu.SizeLong: 0x0080,
}

//
// Bitwise Instruction Dispatcher
//

// assembleBitwise handles all shift, rotate, and bit manipulation instructions.
func (asm *assembler) assembleBitwise(mn Mnemonic, operands []Operand) ([]uint16, error) {
	switch strings.ToLower(mn.Value) {
	case "asl", "asr", "lsl", "lsr", "rol", "ror", "roxl", "roxr":
		return asm.assembleShiftRotate(mn, operands)
	case "btst", "bset", "bclr", "bchg":
		return asm.assembleBitManipulation(mn, operands)
	default:
		return nil, fmt.Errorf("unknown bitwise instruction: %s", mn.Value)
	}
}

//
// Shift / Rotate
//

// assembleShiftRotate encodes ASL/ASR, LSL/LSR, ROL/ROR, ROXL/ROXR.
// Supports both register and memory forms:
//
//	Register form: <op> #imm,Dy  or  <op> Dx,Dy
//	Memory form:   <op> <ea>     (always word-sized)
func (asm *assembler) assembleShiftRotate(mn Mnemonic, operands []Operand) ([]uint16, error) {
	opword := uint16(cpu.OPShiftRotateBase)
	mnLower := strings.ToLower(mn.Value)

	switch len(operands) {
	// Memory form: 1110 0 tt d 11 eeeeee
	case 1:
		if mn.Size != cpu.SizeWord && mn.Size != 0 {
			return nil, fmt.Errorf("%s on memory must be word-sized", mn.Value)
		}
		opword |= shiftRotateMemType[mnLower] | 0x00C0
		dst := operands[0]
		if !isMemoryAlterableEA(dst) {
			return nil, fmt.Errorf("%s memory form requires a memory alterable operand: %s", mn.Value, dst.Raw)
		}

		eaBits, ext, err := asm.encodeEA(dst, cpu.SizeWord)
		if err != nil {
			return nil, err
		}
		opword |= eaBits
		return append([]uint16{opword}, ext...), nil

	// Register form: 1110 ccc/r d sz i/r tt rrr
	case 2:
		opword |= ShiftRotateType[mnLower]
		src, dst := operands[0], operands[1]
		if dst.Mode != cpu.ModeData {
			return nil, fmt.Errorf("destination of %s must be a data register", mn.Value)
		}

		opword |= dst.Register // bits 2–0 = destination
		opword, err := setOpwordSize(opword, mn.Size, BitwiseSize)
		if err != nil {
			return nil, err
		}

		if src.IsImmediate() {
			count, err := asm.parseImmediate(src.Raw)
			if err != nil {
				return nil, fmt.Errorf("invalid shift/rotate count '%s': %w", src.Raw, err)
			}
			if count < 1 || count > 8 {
				return nil, fmt.Errorf("immediate shift/rotate count must be between 1 and 8")
			}
			opword |= (uint16(count%8) << 9)
		} else if src.Mode == cpu.ModeData {
			opword |= 0x0020 // bit 5 = register count source
			opword |= (src.Register << 9)
		} else {
			return nil, fmt.Errorf("source of %s must be data register or immediate", mn.Value)
		}

		return []uint16{opword}, nil

	default:
		return nil, fmt.Errorf("%s requires 1 or 2 operands", mn.Value)
	}
}

//
// Bit Manipulation
//

// assembleBitManipulation handles BTST, BCHG, BCLR, BSET.
func (asm *assembler) assembleBitManipulation(mn Mnemonic, operands []Operand) ([]uint16, error) {
	if len(operands) != 2 {
		return nil, fmt.Errorf("%s requires 2 operands", mn.Value)
	}

	src, dst := operands[0], operands[1]
	mnLower := strings.ToLower(mn.Value)
	if mnLower == "btst" {
		// Dynamic BTST Dn,<ea> allows immediate #<data> destination on MC68000;
		// static BTST #<data>,<ea> does not. Neither allows An.
		if dst.Mode == cpu.ModeAddr || (src.IsImmediate() && dst.IsImmediate()) {
			return nil, fmt.Errorf("BTST destination cannot be An or immediate: %s", dst.Raw)
		}
	} else if !isDataAlterableEA(dst) {
		return nil, fmt.Errorf("%s destination must be data alterable: %s", strings.ToUpper(mnLower), dst.Raw)
	}

	// Determine effective size for EA encoding and bit number modulo.
	// Data registers operate on longs (32 bits), memory on bytes (8 bits).
	eaSize := cpu.SizeByte
	bitModulo := uint64(8)
	if dst.Mode == cpu.ModeData {
		eaSize = cpu.SizeLong
		bitModulo = 32
	}

	// Immediate form: <op> #imm, <ea>
	if src.IsImmediate() {
		val, err := asm.parseImmediate(src.Raw)
		if err != nil {
			return nil, err
		}

		opword := uint16(0x0800) // Base for immediate bit ops
		switch mnLower {
		case "btst":
			// 0x0800 is correct
		case "bchg":
			opword = 0x0840
		case "bclr":
			opword = 0x0880
		case "bset":
			opword = 0x08C0
		}

		eaBits, eaExt, err := asm.encodeEA(dst, eaSize)
		if err != nil {
			return nil, err
		}
		opword |= eaBits

		// Immediate bit number is an unsigned byte in the extension word.
		if val < 0 || val > 255 {
			return nil, fmt.Errorf("%s bit number out of range (0..255): %d", strings.ToUpper(mnLower), val)
		}
		bitNum := uint16(uint64(val) % bitModulo)
		// The bit number is encoded in a single word, with the significant bits in the low byte.
		ext := []uint16{bitNum & 0x00FF}

		return append(append([]uint16{opword}, ext...), eaExt...), nil
	}

	// Register form: <op> Dn, <ea>
	if src.Mode != cpu.ModeData {
		return nil, fmt.Errorf("source of %s must be data register or immediate", mn.Value)
	}

	opword := uint16(cpu.OPBitManipulationBase)
	opword |= (src.Register << 9)

	eaBits, eaExt, err := asm.encodeEA(dst, eaSize)
	if err != nil {
		return nil, err
	}
	opword |= eaBits

	switch mnLower {
	case "btst":
		opword |= 0x0000
	case "bchg":
		opword |= 0x0040
	case "bclr":
		opword |= 0x0080
	case "bset":
		opword |= 0x00C0
	default:
		return nil, fmt.Errorf("invalid bit operation: %s", mn.Value)
	}

	return append([]uint16{opword}, eaExt...), nil
}
