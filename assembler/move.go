package assembler

import (
	"fmt"
	"strings"

	"github.com/Urethramancer/m68k/cpu"
)

// assembleMove handles MOVE, MOVEA, and MOVEQ instructions.
func (asm *assembler) assembleMove(mn Mnemonic, operands []Operand, pc uint32) ([]uint16, error) {
	if len(operands) != 2 {
		return nil, fmt.Errorf("%s requires 2 operands", strings.ToUpper(mn.Value))
	}
	src, dst := operands[0], operands[1]
	mnLower := strings.ToLower(mn.Value)

	// Explicit MOVEQ must have an immediate signed 8-bit source, Dn destination, and .L/unsuffixed size.
	if mnLower == "moveq" {
		if mn.Size == cpu.SizeWord || mn.Size == cpu.SizeByte {
			return nil, fmt.Errorf("MOVEQ only supports .L size")
		}
		if dst.Mode != cpu.ModeData || !src.IsImmediate() {
			return nil, fmt.Errorf("MOVEQ requires immediate source and data register destination")
		}
		val, err := asm.parseConstant(src.Raw)
		if err != nil {
			return nil, fmt.Errorf("invalid MOVEQ immediate '%s': %w", src.Raw, err)
		}
		if val < -128 || val > 127 {
			return nil, fmt.Errorf("MOVEQ immediate out of signed 8-bit range: %d", val)
		}
		opword := uint16(cpu.OPMOVEQ) | (dst.Register << 9) | (uint16(val) & 0x00FF)
		return []uint16{opword}, nil
	}

	// Explicit MOVEA must target an address register.
	if mnLower == "movea" && dst.Mode != cpu.ModeAddr {
		return nil, fmt.Errorf("MOVEA destination must be an address register")
	}

	// Implicit MOVEQ optimization for MOVE.L #imm8, Dn
	if asm.canBeMoveq(mn, src, dst) {
		val, _ := asm.parseConstant(src.Raw)
		opword := uint16(cpu.OPMOVEQ) | (dst.Register << 9) | (uint16(val) & 0x00FF)
		return []uint16{opword}, nil
	}

	// MOVEA (destination is an address register)
	if dst.Mode == cpu.ModeAddr {
		var opword uint16
		switch mn.Size {
		case cpu.SizeWord:
			opword = 0x3040
		case cpu.SizeLong:
			opword = 0x2040
		default:
			return nil, fmt.Errorf("MOVEA only supports .W or .L sizes")
		}

		srcBits, srcExt, err := asm.encodeEA(src, mn.Size)
		if err != nil {
			return nil, err
		}

		opword |= (dst.Register << 9)
		opword |= srcBits
		return append([]uint16{opword}, srcExt...), nil
	}

	// General MOVE
	if mn.Size == cpu.SizeByte && src.Mode == cpu.ModeAddr {
		return nil, fmt.Errorf("MOVE.B with address register source is illegal")
	}
	if !isDataAlterableEA(dst) {
		return nil, fmt.Errorf("MOVE destination must be data alterable: %s", dst.Raw)
	}

	opword := uint16(cpu.OPMOVE)
	switch mn.Size {
	case cpu.SizeByte:
		opword |= 0x1000
	case cpu.SizeWord:
		opword |= 0x3000
	case cpu.SizeLong:
		opword |= 0x2000
	default:
		return nil, fmt.Errorf("unsupported MOVE size")
	}

	srcBits, srcExt, err := asm.encodeEA(src, mn.Size)
	if err != nil {
		return nil, err
	}
	_, dstExt, err := asm.encodeEA(dst, mn.Size)
	if err != nil {
		return nil, err
	}

	opword |= (dst.Register << 9) | (dst.Mode << 6) | srcBits

	words := []uint16{opword}
	words = append(words, srcExt...)
	words = append(words, dstExt...)
	return words, nil
}

// canBeMoveq checks if a MOVE instruction can be encoded as MOVEQ.
// MOVEQ encodes an immediate signed 8-bit constant (-128..127) into a data register.
func (asm *assembler) canBeMoveq(mn Mnemonic, src Operand, dst Operand) bool {
	if !strings.EqualFold(mn.Value, "move") {
		return false
	}
	if mn.Size != cpu.SizeLong && mn.Size != cpu.SizeInvalid {
		return false
	}
	if dst.Mode == cpu.ModeData && src.IsImmediate() {
		val, err := asm.parseConstant(src.Raw)
		if err != nil {
			return false
		}
		return val >= -128 && val <= 127
	}
	return false
}
