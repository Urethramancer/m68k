package assembler

import (
	"fmt"
	"strings"

	"github.com/Urethramancer/m68k/cpu"
)

// isQuickImmediate checks if an operand is an immediate value between 1 and 8.
func (asm *assembler) isQuickImmediate(src Operand) bool {
	if !src.IsImmediate() {
		return false
	}
	val, err := asm.parseImmediate(src.Raw)
	return err == nil && val >= 1 && val <= 8
}

// assembleMath handles all integer arithmetic instructions.
func (asm *assembler) assembleMath(mn Mnemonic, operands []Operand) ([]uint16, error) {
	switch strings.ToLower(mn.Value) {
	case "add", "adda", "addq", "addi":
		return asm.assembleAdd(mn, operands)
	case "sub", "suba", "subq", "subi":
		return asm.assembleSub(mn, operands)
	case "addx", "subx":
		return asm.assembleAddxSubx(mn, operands)
	case "muls", "mulu":
		return asm.assembleMul(mn, operands)
	case "divs", "divu":
		return asm.assembleDiv(mn, operands)
	}
	return nil, fmt.Errorf("unknown math instruction: %s", mn.Value)
}

// assembleAdd and assembleSub are now simple wrappers for the merged helper function.
func (asm *assembler) assembleAdd(mn Mnemonic, operands []Operand) ([]uint16, error) {
	return asm.assembleAddSub(mn, operands, true)
}

func (asm *assembler) assembleSub(mn Mnemonic, operands []Operand) ([]uint16, error) {
	return asm.assembleAddSub(mn, operands, false)
}

// assembleAddSub is a merged helper for both ADD and SUB variants.
func (asm *assembler) assembleAddSub(mn Mnemonic, operands []Operand, isAdd bool) ([]uint16, error) {
	if len(operands) != 2 {
		return nil, fmt.Errorf("%s requires 2 operands", strings.ToUpper(mn.Value))
	}
	src, dst := operands[0], operands[1]
	mnLower := strings.ToLower(mn.Value)

	// Set opcodes based on the operation type
	var opq, opi, opa, op uint16
	if isAdd {
		opq, opi, opa, op = cpu.OPADDQ, cpu.OPADDI, cpu.OPADDA, cpu.OPADD
	} else {
		opq, opi, opa, op = cpu.OPSUBQ, cpu.OPSUBI, cpu.OPSUBA, cpu.OPSUB
	}

	// Explicit ADDQ/SUBQ must have immediate 1..8.
	isExplicitQ := mnLower == "addq" || mnLower == "subq"
	isExplicitI := mnLower == "addi" || mnLower == "subi"
	isExplicitA := mnLower == "adda" || mnLower == "suba"

	if isExplicitQ {
		if !asm.isQuickImmediate(src) {
			return nil, fmt.Errorf("%s requires an immediate value between 1 and 8", strings.ToUpper(mnLower))
		}
	}

	// ADDQ/SUBQ (explicit, or implicit optimization for ADD/SUB #1..8)
	if isExplicitQ || (!isExplicitI && !isExplicitA && asm.isQuickImmediate(src)) {
		if !isAlterableEA(dst) {
			return nil, fmt.Errorf("%s destination must be alterable: %s", strings.ToUpper(mnLower), dst.Raw)
		}
		if dst.Mode == cpu.ModeAddr && mn.Size == cpu.SizeByte {
			return nil, fmt.Errorf("%s on address register cannot be byte-sized", strings.ToUpper(mnLower))
		}
		opword := opq
		val, _ := asm.parseImmediate(src.Raw)
		data := uint16(val)
		if val == 8 {
			data = 0
		}
		opword |= (data << 9)

		var err error
		opword, err = setOpwordSize(opword, mn.Size, SizeBits)
		if err != nil {
			return nil, err
		}

		eaBits, ext, err := asm.encodeEA(dst, mn.Size)
		if err != nil {
			return nil, err
		}
		opword |= eaBits
		return append([]uint16{opword}, ext...), nil
	}

	// ADDA/SUBA (explicit, or ADD/SUB targeting an address register — must precede ADDI/SUBI)
	if isExplicitA || (!isExplicitI && dst.Mode == cpu.ModeAddr) {
		if dst.Mode != cpu.ModeAddr {
			return nil, fmt.Errorf("%s destination must be an address register", strings.ToUpper(mnLower))
		}
		opword := opa
		var err error
		opword, err = setOpwordSize(opword, mn.Size, SizeBitsAddr)
		if err != nil {
			return nil, err
		}
		opword |= (dst.Register << 9)

		eaBits, ext, err := asm.encodeEA(src, mn.Size)
		if err != nil {
			return nil, err
		}
		opword |= eaBits
		return append([]uint16{opword}, ext...), nil
	}

	// ADDI/SUBI (immediate source; destination must be data alterable on MC68000)
	if isExplicitI || src.IsImmediate() {
		if !src.IsImmediate() {
			return nil, fmt.Errorf("%s source must be immediate", strings.ToUpper(mnLower))
		}
		if !isDataAlterableEA(dst) {
			return nil, fmt.Errorf("%s destination must be data alterable: %s", strings.ToUpper(mnLower), dst.Raw)
		}
		opword := opi
		var err error
		opword, err = setOpwordSize(opword, mn.Size, SizeBitsSingleOp)
		if err != nil {
			return nil, err
		}

		eaBits, ext, err := asm.encodeEA(dst, mn.Size)
		if err != nil {
			return nil, err
		}
		opword |= eaBits

		val, err := asm.parseImmediate(src.Raw)
		if err != nil {
			return nil, err
		}

		immExt := encodeImmediateWords(val, mn.Size)
		return append([]uint16{opword}, append(immExt, ext...)...), nil
	}

	// Standard ADD/SUB (register or memory destination)
	opword := op
	var err error
	opword, err = setOpwordSize(opword, mn.Size, SizeBits)
	if err != nil {
		return nil, err
	}

	var eaBits uint16
	var ext []uint16

	if dst.Mode == cpu.ModeData {
		if src.Mode == cpu.ModeAddr && mn.Size == cpu.SizeByte {
			return nil, fmt.Errorf("%s.b with address register source is illegal", strings.ToUpper(mnLower))
		}
		opword |= (dst.Register << 9)
		eaBits, ext, err = asm.encodeEA(src, mn.Size)
	} else {
		if src.Mode != cpu.ModeData {
			return nil, fmt.Errorf("%s with memory destination requires a data register source", strings.ToUpper(mnLower))
		}
		if !isMemoryAlterableEA(dst) {
			return nil, fmt.Errorf("%s memory destination must be memory alterable: %s", strings.ToUpper(mnLower), dst.Raw)
		}
		opword |= 0x0100 // direction bit: Dn to EA
		opword |= (src.Register << 9)
		eaBits, ext, err = asm.encodeEA(dst, mn.Size)
	}
	if err != nil {
		return nil, err
	}

	opword |= eaBits
	return append([]uint16{opword}, ext...), nil
}

func (asm *assembler) assembleAddxSubx(mn Mnemonic, operands []Operand) ([]uint16, error) {
	if len(operands) != 2 {
		return nil, fmt.Errorf("%s requires 2 operands", strings.ToUpper(mn.Value))
	}
	src, dst := operands[0], operands[1]

	var opword uint16
	if mn.Value == "addx" {
		opword = uint16(cpu.OPADDX)
	} else {
		opword = uint16(cpu.OPSUBX)
	}

	var err error
	opword, err = setOpwordSize(opword, mn.Size, SizeBits)
	if err != nil {
		return nil, err
	}

	if src.Mode == cpu.ModeData && dst.Mode == cpu.ModeData {
		opword |= (dst.Register << 9) | src.Register
	} else if src.Mode == cpu.ModeAddrPreDec && dst.Mode == cpu.ModeAddrPreDec {
		opword |= 0x0008
		opword |= (dst.Register << 9) | src.Register
	} else {
		return nil, fmt.Errorf("invalid operand combination for %s", strings.ToUpper(mn.Value))
	}
	return []uint16{opword}, nil
}

func (asm *assembler) assembleMul(mn Mnemonic, operands []Operand) ([]uint16, error) {
	if len(operands) != 2 {
		return nil, fmt.Errorf("MUL requires 2 operands (<ea>, Dn)")
	}
	src, dst := operands[0], operands[1]

	if dst.Mode != cpu.ModeData {
		return nil, fmt.Errorf("destination of MUL must be a data register")
	}
	if src.Mode == cpu.ModeAddr {
		return nil, fmt.Errorf("source of MUL cannot be an address register")
	}
	if mn.Size != cpu.SizeWord && mn.Size != cpu.SizeInvalid {
		return nil, fmt.Errorf("MUL only supports word size (.w)")
	}

	var opword uint16
	if mn.Value == "muls" {
		opword = uint16(cpu.OPMULS)
	} else {
		opword = uint16(cpu.OPMULU)
	}
	opword |= (dst.Register << 9)

	eaBits, ext, err := asm.encodeEA(src, mn.Size)
	if err != nil {
		return nil, err
	}
	opword |= eaBits
	return append([]uint16{opword}, ext...), nil
}

func (asm *assembler) assembleDiv(mn Mnemonic, operands []Operand) ([]uint16, error) {
	if len(operands) != 2 {
		return nil, fmt.Errorf("DIV requires 2 operands (<ea>, Dn)")
	}
	src, dst := operands[0], operands[1]

	if dst.Mode != cpu.ModeData {
		return nil, fmt.Errorf("destination of DIV must be a data register")
	}
	if src.Mode == cpu.ModeAddr {
		return nil, fmt.Errorf("source of DIV cannot be an address register")
	}
	if mn.Size != cpu.SizeWord && mn.Size != cpu.SizeInvalid {
		return nil, fmt.Errorf("DIV only supports word size (.w)")
	}

	var opword uint16
	if mn.Value == "divs" {
		opword = uint16(cpu.OPDIVS)
	} else {
		opword = uint16(cpu.OPDIVU)
	}
	opword |= (dst.Register << 9)

	eaBits, ext, err := asm.encodeEA(src, mn.Size)
	if err != nil {
		return nil, err
	}
	opword |= eaBits
	return append([]uint16{opword}, ext...), nil
}
