package assembler

import (
	"fmt"
	"strings"

	"github.com/Urethramancer/m68k/cpu"
)

// assembleStatus handles instructions involving SR, CCR, and USP.
func (asm *assembler) assembleStatus(mn Mnemonic, operands []Operand) ([]uint16, error) {
	if len(operands) != 2 {
		return nil, fmt.Errorf("%s requires 2 operands", strings.ToUpper(mn.Value))
	}

	op1, op2 := operands[0], operands[1]

	switch strings.ToLower(mn.Value) {

	// MOVE SR/CCR/USP variants
	case "move":
		switch {
		// MOVE <ea>, SR
		case strings.EqualFold(op2.Raw, "sr"):
			if mn.Size != cpu.SizeInvalid && mn.Size != cpu.SizeWord {
				return nil, fmt.Errorf("MOVE to SR only supports word size (.w)")
			}
			return asm.assembleMoveToSr(op1)

		// MOVE <ea>, CCR
		case strings.EqualFold(op2.Raw, "ccr"):
			if mn.Size != cpu.SizeInvalid && mn.Size != cpu.SizeWord {
				return nil, fmt.Errorf("MOVE to CCR only supports word size (.w)")
			}
			return asm.assembleMoveToCcr(op1)

		// MOVE SR, <ea>
		case strings.EqualFold(op1.Raw, "sr"):
			if mn.Size != cpu.SizeInvalid && mn.Size != cpu.SizeWord {
				return nil, fmt.Errorf("MOVE from SR only supports word size (.w)")
			}
			return asm.assembleMoveFromSr(op2)

		// MOVE CCR, <ea>
		case strings.EqualFold(op1.Raw, "ccr"):
			if mn.Size != cpu.SizeInvalid && mn.Size != cpu.SizeWord {
				return nil, fmt.Errorf("MOVE from CCR only supports word size (.w)")
			}
			return asm.assembleMoveFromCcr(op2)

		// MOVE <ea>, USP
		case strings.EqualFold(op2.Raw, "usp"):
			if mn.Size != cpu.SizeInvalid && mn.Size != cpu.SizeLong {
				return nil, fmt.Errorf("MOVE to USP only supports long size (.l)")
			}
			return assembleMoveToUsp(op1)

		// MOVE USP, <ea>
		case strings.EqualFold(op1.Raw, "usp"):
			if mn.Size != cpu.SizeInvalid && mn.Size != cpu.SizeLong {
				return nil, fmt.Errorf("MOVE from USP only supports long size (.l)")
			}
			return assembleMoveFromUsp(op2)

		default:
			return nil, fmt.Errorf("invalid MOVE combination for status registers")
		}

	// ANDI to SR/CCR
	case "andi":
		if strings.EqualFold(op2.Raw, "sr") {
			if mn.Size != cpu.SizeInvalid && mn.Size != cpu.SizeWord {
				return nil, fmt.Errorf("ANDI to SR only supports word size (.w)")
			}
			return asm.assembleLogicImmediateToSr(cpu.OPANDItoSR, op1, "ANDI", false)
		}
		if strings.EqualFold(op2.Raw, "ccr") {
			if mn.Size != cpu.SizeInvalid && mn.Size != cpu.SizeByte {
				return nil, fmt.Errorf("ANDI to CCR only supports byte size (.b)")
			}
			return asm.assembleLogicImmediateToSr(cpu.OPANDItoCCR, op1, "ANDI", true)
		}
		return nil, fmt.Errorf("ANDI status register destination must be SR or CCR")

	// ORI to SR/CCR
	case "ori":
		if strings.EqualFold(op2.Raw, "sr") {
			if mn.Size != cpu.SizeInvalid && mn.Size != cpu.SizeWord {
				return nil, fmt.Errorf("ORI to SR only supports word size (.w)")
			}
			return asm.assembleLogicImmediateToSr(cpu.OPORItoSR, op1, "ORI", false)
		}
		if strings.EqualFold(op2.Raw, "ccr") {
			if mn.Size != cpu.SizeInvalid && mn.Size != cpu.SizeByte {
				return nil, fmt.Errorf("ORI to CCR only supports byte size (.b)")
			}
			return asm.assembleLogicImmediateToSr(cpu.OPORItoCCR, op1, "ORI", true)
		}
		return nil, fmt.Errorf("ORI status register destination must be SR or CCR")

	// EORI to SR/CCR
	case "eori":
		if strings.EqualFold(op2.Raw, "sr") {
			if mn.Size != cpu.SizeInvalid && mn.Size != cpu.SizeWord {
				return nil, fmt.Errorf("EORI to SR only supports word size (.w)")
			}
			return asm.assembleLogicImmediateToSr(cpu.OPEORItoSR, op1, "EORI", false)
		}
		if strings.EqualFold(op2.Raw, "ccr") {
			if mn.Size != cpu.SizeInvalid && mn.Size != cpu.SizeByte {
				return nil, fmt.Errorf("EORI to CCR only supports byte size (.b)")
			}
			return asm.assembleLogicImmediateToSr(cpu.OPEORItoCCR, op1, "EORI", true)
		}
		return nil, fmt.Errorf("EORI status register destination must be SR or CCR")
	}

	return nil, fmt.Errorf("unknown status register instruction: %s", mn.Value)
}

// MOVE <ea>, SR
func (asm *assembler) assembleMoveToSr(src Operand) ([]uint16, error) {
	if src.Mode == cpu.ModeAddr {
		return nil, fmt.Errorf("MOVE to SR source cannot be an address register")
	}
	if src.IsImmediate() {
		val, err := asm.parseImmediate(src.Raw)
		if err != nil {
			return nil, fmt.Errorf("MOVE to SR invalid immediate '%s': %w", src.Raw, err)
		}
		if val < -32768 || val > 0xFFFF {
			return nil, fmt.Errorf("MOVE to SR immediate out of 16-bit range: %d", val)
		}
	}
	eaBits, eaExt, err := asm.encodeEA(src, cpu.SizeWord)
	if err != nil {
		return nil, err
	}
	opword := uint16(cpu.OPMOVEToSR)
	opword |= eaBits
	return append([]uint16{opword}, eaExt...), nil
}

// MOVE <ea>, CCR
func (asm *assembler) assembleMoveToCcr(src Operand) ([]uint16, error) {
	if src.Mode == cpu.ModeAddr {
		return nil, fmt.Errorf("MOVE to CCR source cannot be an address register")
	}
	if src.IsImmediate() {
		val, err := asm.parseImmediate(src.Raw)
		if err != nil {
			return nil, fmt.Errorf("MOVE to CCR invalid immediate '%s': %w", src.Raw, err)
		}
		if val < -32768 || val > 0xFFFF {
			return nil, fmt.Errorf("MOVE to CCR immediate out of 16-bit range: %d", val)
		}
	}
	eaBits, eaExt, err := asm.encodeEA(src, cpu.SizeWord)
	if err != nil {
		return nil, err
	}
	opword := uint16(cpu.OPMOVEToCCR)
	opword |= eaBits
	return append([]uint16{opword}, eaExt...), nil
}

// MOVE SR, <ea>
func (asm *assembler) assembleMoveFromSr(dst Operand) ([]uint16, error) {
	if !isDataAlterableEA(dst) {
		return nil, fmt.Errorf("MOVE from SR destination must be data alterable: %s", dst.Raw)
	}
	eaBits, eaExt, err := asm.encodeEA(dst, cpu.SizeWord)
	if err != nil {
		return nil, err
	}
	opword := uint16(cpu.OPMOVEFromSR)
	opword |= eaBits
	return append([]uint16{opword}, eaExt...), nil
}

// MOVE CCR, <ea>
func (asm *assembler) assembleMoveFromCcr(dst Operand) ([]uint16, error) {
	if !isDataAlterableEA(dst) {
		return nil, fmt.Errorf("MOVE from CCR destination must be data alterable: %s", dst.Raw)
	}
	eaBits, eaExt, err := asm.encodeEA(dst, cpu.SizeWord)
	if err != nil {
		return nil, err
	}
	opword := uint16(cpu.OPMOVEFromCCR)
	opword |= eaBits
	return append([]uint16{opword}, eaExt...), nil
}

// MOVE An, USP
func assembleMoveToUsp(src Operand) ([]uint16, error) {
	if src.Mode != cpu.ModeAddr {
		return nil, fmt.Errorf("source for MOVE to USP must be an address register (An)")
	}
	opword := uint16(cpu.OPMOVEToUSP)
	opword |= src.Register
	return []uint16{opword}, nil
}

// MOVE USP, An
func assembleMoveFromUsp(dst Operand) ([]uint16, error) {
	if dst.Mode != cpu.ModeAddr {
		return nil, fmt.Errorf("destination for MOVE from USP must be an address register (An)")
	}
	opword := uint16(cpu.OPMOVEFromUSP)
	opword |= dst.Register
	return []uint16{opword}, nil
}

// ANDI/ORI/EORI to SR or CCR
// These instructions operate only with an immediate source operand.
// e.g.  ANDI #$2700,SR  or  EORI #$FF,CCR
func (asm *assembler) assembleLogicImmediateToSr(baseOpcode uint16, src Operand, opname string, isCCR bool) ([]uint16, error) {
	if !src.IsImmediate() {
		return nil, fmt.Errorf("%s requires an immediate source operand", opname)
	}
	val, err := asm.parseImmediate(src.Raw)
	if err != nil {
		return nil, fmt.Errorf("%s invalid immediate '%s': %w", opname, src.Raw, err)
	}
	if isCCR {
		if val < -128 || val > 0xFF {
			return nil, fmt.Errorf("%s to CCR immediate out of 8-bit range: %d", opname, val)
		}
		return []uint16{baseOpcode, uint16(val & 0xFF)}, nil
	}
	if val < -32768 || val > 0xFFFF {
		return nil, fmt.Errorf("%s to SR immediate out of 16-bit range: %d", opname, val)
	}
	return []uint16{baseOpcode, uint16(val)}, nil
}
