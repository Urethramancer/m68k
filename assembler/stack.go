package assembler

import (
	"fmt"
	"strings"

	"github.com/Urethramancer/m68k/cpu"
)

// assembleStack handles LINK and UNLK stack operations.
func (asm *assembler) assembleStack(mn Mnemonic, operands []Operand) ([]uint16, error) {
	switch strings.ToLower(mn.Value) {
	case "link":
		return asm.assembleLink(mn, operands)
	case "unlk":
		return assembleUnlk(mn, operands)
	default:
		return nil, fmt.Errorf("unknown stack instruction: %s", mn.Value)
	}
}

// LINK

// assembleLink assembles the LINK instruction.
// Syntax: LINK An, #<displacement>
// Example: LINK A6, #-32
// Opcode: 0100 1110 0101 0 | An
func (asm *assembler) assembleLink(mn Mnemonic, operands []Operand) ([]uint16, error) {
	if len(operands) != 2 {
		return nil, fmt.Errorf("LINK requires 2 operands: (An, #<displacement>)")
	}
	if mn.Size != cpu.SizeInvalid && mn.Size != cpu.SizeWord {
		return nil, fmt.Errorf("LINK only supports word size (.w)")
	}

	regOp, immOp := operands[0], operands[1]

	if regOp.Mode != cpu.ModeAddr {
		return nil, fmt.Errorf("first operand of LINK must be an address register (An)")
	}
	if !immOp.IsImmediate() {
		return nil, fmt.Errorf("second operand of LINK must be an immediate displacement")
	}
	disp, err := asm.parseImmediate(immOp.Raw)
	if err != nil {
		return nil, fmt.Errorf("invalid LINK displacement '%s': %w", immOp.Raw, err)
	}
	if disp < -32768 || disp > 32767 {
		return nil, fmt.Errorf("LINK displacement out of signed 16-bit range: %d", disp)
	}

	opword := uint16(cpu.OPLINK)
	opword |= regOp.Register

	return []uint16{opword, uint16(int16(disp))}, nil
}

// UNLK

// assembleUnlk assembles the UNLK instruction.
// Syntax: UNLK An
// Example: UNLK A6
// Opcode: 0100 1110 0101 1 | An
func assembleUnlk(mn Mnemonic, operands []Operand) ([]uint16, error) {
	if len(operands) != 1 {
		return nil, fmt.Errorf("UNLK requires 1 operand: (An)")
	}
	if mn.Size != cpu.SizeInvalid {
		return nil, fmt.Errorf("UNLK does not take a size suffix")
	}

	regOp := operands[0]
	if regOp.Mode != cpu.ModeAddr {
		return nil, fmt.Errorf("operand of UNLK must be an address register (An)")
	}

	opword := uint16(cpu.OPUNLK)
	opword |= regOp.Register

	return []uint16{opword}, nil
}
