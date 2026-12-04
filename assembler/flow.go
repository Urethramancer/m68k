package assembler

import (
	"fmt"
	"strings"

	"github.com/Urethramancer/m68k/cpu"
)

// assembleFlow dispatches to the correct flow-control assembly function.
func (asm *assembler) assembleFlow(mn Mnemonic, operands []Operand, labels map[string]uint32, pc uint32, size uint32) ([]uint16, error) {
	switch mn.Value {
	case "jmp", "jsr":
		return asm.assembleJmpJsr(mn, operands, labels)
	case "rts":
		return assembleRts()
	case "rtr":
		return assembleRtr()
	case "rte":
		return assembleRte()
	case "bra", "bsr", "bhi", "bls", "bcc", "bcs", "bne", "beq", "bvc", "bvs", "bpl", "bmi", "bge", "blt", "bgt", "ble":
		return assembleBra(mn, operands, labels, pc, size)
	}
	return nil, fmt.Errorf("unknown flow instruction: %s", mn.Value)
}

// getSizeBra calculates the optimal size for a branch instruction during the sizing pass.
func (asm *assembler) getSizeBra(n *Node, pc uint32) uint32 {
	// If size is explicitly specified (e.g., bra.s), respect it.
	if n.Mnemonic.Size == cpu.SizeByte {
		return 2
	}
	if n.Mnemonic.Size == cpu.SizeWord {
		return 4
	}

	// If no operand, it's an error, but for sizing assume short.
	if len(n.Operands) == 0 {
		return 2
	}

	label := strings.ToLower(strings.TrimSpace(n.Operands[0].Raw))
	target, ok := asm.labels[label]
	if !ok {
		// Forward reference: assume long branch (worst case) to be safe.
		return 4
	}

	offset := int32(target) - int32(pc+2)
	if offset == 0 {
		// A short branch with a zero displacement is indistinguishable from
		// the word form's prefix. Pin this branch to the word form; without
		// it the sizing pass would oscillate as the target shifts.
		n.forceLong = true
		return 4
	}
	if n.forceLong {
		return 4
	}
	if offset >= -128 && offset <= 127 {
		return 2 // Fits in a short branch.
	}
	return 4 // Requires a long branch.
}

// JMP / JSR

func (asm *assembler) assembleJmpJsr(mn Mnemonic, operands []Operand, labels map[string]uint32) ([]uint16, error) {
	if len(operands) != 1 {
		return nil, fmt.Errorf("%s requires 1 operand", strings.ToUpper(mn.Value))
	}
	src := operands[0]

	opword := uint16(cpu.OPJSR)
	if mn.Value == "jmp" {
		opword = cpu.OPJMP
	}

	// Label as absolute long
	if target, ok := labels[strings.ToLower(src.Raw)]; ok {
		if mn.Value == "jmp" {
			return []uint16{0x4EF9, uint16(target >> 16), uint16(target)}, nil
		}
		return []uint16{0x4EB9, uint16(target >> 16), uint16(target)}, nil
	}

	// Otherwise encode EA
	eaBits, eaExt, err := asm.encodeEA(src, cpu.SizeLong)
	if err != nil {
		return nil, err
	}
	opword |= eaBits

	return append([]uint16{opword}, eaExt...), nil
}

// Branches (BRA/BSR/Bcc)

func assembleBra(mn Mnemonic, operands []Operand, labels map[string]uint32, pc uint32, size uint32) ([]uint16, error) {
	if len(operands) != 1 {
		return nil, fmt.Errorf("branch instruction requires 1 operand")
	}
	label := strings.ToLower(strings.TrimSpace(operands[0].Raw))

	baseOpcode, ok := cpu.BranchOpcodes[mn.Value]
	if !ok {
		return nil, fmt.Errorf("unknown branch type: %s", mn.Value)
	}

	target, ok := labels[label]
	if !ok {
		return nil, fmt.Errorf("undefined label: %s", label)
	}

	offset := int32(target) - int32(pc+2)
	if size == 2 {
		if offset == 0 {
			return nil, fmt.Errorf("short branch to '%s' would have a zero displacement; use the word form", label)
		}
		if offset < -128 || offset > 127 {
			return nil, fmt.Errorf("short branch to '%s' out of range (%d)", label, offset)
		}
		baseOpcode |= uint16(offset & 0xFF)
		return []uint16{baseOpcode}, nil
	}

	if offset < -32768 || offset > 32767 {
		return nil, fmt.Errorf("branch to '%s' out of range (%d)", label, offset)
	}
	return []uint16{baseOpcode, uint16(offset & 0xFFFF)}, nil
}

// Scc (Set Conditional)

func (asm *assembler) assembleScc(mn Mnemonic, operands []Operand) ([]uint16, error) {
	if len(operands) != 1 {
		return nil, fmt.Errorf("scc requires 1 operand")
	}
	if mn.Size != cpu.SizeInvalid && mn.Size != cpu.SizeByte {
		return nil, fmt.Errorf("%s only supports byte size (.b)", mn.Value)
	}
	dst := operands[0]

	condStr := strings.ToLower(strings.TrimPrefix(mn.Value, "s"))
	condCode, ok := cpu.ConditionCodes[condStr]
	if !ok {
		return nil, fmt.Errorf("unknown condition code '%s' for scc", condStr)
	}

	if !isDataAlterableEA(dst) {
		return nil, fmt.Errorf("scc destination must be data alterable: %s", dst.Raw)
	}

	eaBits, ext, err := asm.encodeEA(dst, cpu.SizeByte)
	if err != nil {
		return nil, err
	}

	opword := uint16(cpu.OPScc)
	opword |= condCode << 8
	opword |= eaBits

	return append([]uint16{opword}, ext...), nil
}

// DBcc (Decrement & Branch Conditional)

func (asm *assembler) assembleDbcc(mn Mnemonic, operands []Operand, labels map[string]uint32, pc uint32) ([]uint16, error) {
	if len(operands) != 2 {
		return nil, fmt.Errorf("dbcc requires 2 operands (Dn, label)")
	}
	src, dst := operands[0], operands[1]

	if src.Mode != cpu.ModeData {
		return nil, fmt.Errorf("first operand of dbcc must be a data register")
	}

	condStr := strings.ToLower(strings.TrimPrefix(mn.Value, "db"))
	if condStr == "ra" {
		condStr = "f"
	}

	condCode, ok := cpu.ConditionCodes[condStr]
	if !ok {
		return nil, fmt.Errorf("unknown condition code '%s' for dbcc", condStr)
	}

	opword := uint16(cpu.OPDBcc)
	opword |= condCode << 8
	opword |= src.Register

	labelName := strings.ToLower(strings.TrimSpace(dst.Raw))
	target, ok := labels[labelName]
	if !ok {
		return nil, fmt.Errorf("undefined label '%s'", labelName)
	}

	offset := int32(target) - int32(pc+2)
	if offset < -32768 || offset > 32767 {
		return nil, fmt.Errorf("branch target out of range for dbcc")
	}

	return []uint16{opword, uint16(offset & 0xFFFF)}, nil
}

// Returns

func assembleRts() ([]uint16, error) { return []uint16{cpu.OPRTS}, nil }
func assembleRtr() ([]uint16, error) { return []uint16{cpu.OPRTR}, nil }
func assembleRte() ([]uint16, error) { return []uint16{cpu.OPRTE}, nil }
