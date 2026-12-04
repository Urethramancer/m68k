package assembler

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Urethramancer/m68k/cpu"
)

// assembleMovem assembles MOVEM instructions.
func (asm *assembler) assembleMovem(mn Mnemonic, operands []Operand) ([]uint16, error) {
	if len(operands) != 2 {
		return nil, fmt.Errorf("MOVEM requires 2 operands")
	}

	src, dst := operands[0], operands[1]
	sz := mn.Size
	if sz == cpu.SizeInvalid {
		sz = cpu.SizeWord
	}
	if sz != cpu.SizeWord && sz != cpu.SizeLong {
		return nil, fmt.Errorf("MOVEM only supports .W or .L sizes")
	}

	// Determine direction by checking which operand is a valid register list.
	_, srcErr := parseMovemList(src.Raw)
	_, dstErr := parseMovemList(dst.Raw)

	// MOVEM <reglist>, <ea> — store
	if srcErr == nil && dstErr != nil {
		return asm.assembleMovemStore(src, dst, sz)
	}

	// MOVEM <ea>, <reglist> — load
	if dstErr == nil && srcErr != nil {
		return asm.assembleMovemLoad(src, dst, sz)
	}

	return nil, fmt.Errorf("invalid MOVEM syntax: must include a valid register list and memory operand")
}

// Store form: MOVEM <reglist>, <ea>
func (asm *assembler) assembleMovemStore(src Operand, dst Operand, sz cpu.Size) ([]uint16, error) {
	if !isValidMovemStoreEA(dst) {
		return nil, fmt.Errorf("invalid destination addressing mode for MOVEM: %s", dst.Raw)
	}
	regmask, err := parseMovemList(src.Raw)
	if err != nil {
		return nil, err
	}

	opword := uint16(cpu.OPMOVEM)
	if sz == cpu.SizeLong {
		opword |= 0x0040
	}

	dstEA, dstExt, err := asm.encodeEA(dst, sz)
	if err != nil {
		return nil, err
	}

	opword |= dstEA

	// Pre-decrement mode reverses register order.
	if dst.Mode == cpu.ModeAddrPreDec {
		// 68k stores from highest to lowest register: A7→D0
		regmask = reverseMovemMask(regmask)
	}

	return append([]uint16{opword, regmask}, dstExt...), nil
}

// Load form: MOVEM <ea>, <reglist>
func (asm *assembler) assembleMovemLoad(src Operand, dst Operand, sz cpu.Size) ([]uint16, error) {
	if !isValidMovemLoadEA(src) {
		return nil, fmt.Errorf("invalid source addressing mode for MOVEM: %s", src.Raw)
	}
	regmask, err := parseMovemList(dst.Raw)
	if err != nil {
		return nil, err
	}

	opword := uint16(cpu.OPMOVEM)
	if sz == cpu.SizeLong {
		opword |= 0x0040
	}

	srcEA, srcExt, err := asm.encodeEA(src, sz)
	if err != nil {
		return nil, err
	}

	opword |= 0x0400 // direction = memory → registers
	opword |= srcEA

	return append([]uint16{opword, regmask}, srcExt...), nil
}

// isValidMovemStoreEA checks MC68000 control alterable modes plus -(An).
func isValidMovemStoreEA(op Operand) bool {
	switch op.Mode {
	case cpu.ModeAddrInd, cpu.ModeAddrPreDec, cpu.ModeAddrDisp, cpu.ModeAddrIndex:
		return true
	case cpu.ModeOther:
		return op.Register == cpu.ModeAbsShort || op.Register == cpu.ModeAbsLong
	default:
		return false
	}
}

// isValidMovemLoadEA checks MC68000 control modes plus (An)+.
func isValidMovemLoadEA(op Operand) bool {
	switch op.Mode {
	case cpu.ModeAddrInd, cpu.ModeAddrPostInc, cpu.ModeAddrDisp, cpu.ModeAddrIndex:
		return true
	case cpu.ModeOther:
		return op.Register == cpu.ModeAbsShort || op.Register == cpu.ModeAbsLong ||
			op.Register == cpu.ModePCRelative || op.Register == cpu.RegPCIndex
	default:
		return false
	}
}

// Parse register list (e.g. "d0-d3/a1/a3")
func parseMovemList(list string) (uint16, error) {
	var mask uint16
	parts := strings.Split(list, "/")

	for _, p := range parts {
		p = strings.TrimSpace(strings.ToLower(p))
		if p == "" {
			continue
		}

		if strings.Contains(p, "-") {
			rng := strings.Split(p, "-")
			if len(rng) != 2 {
				return 0, fmt.Errorf("invalid MOVEM range: %s", p)
			}
			rng[0] = strings.TrimSpace(rng[0])
			rng[1] = strings.TrimSpace(rng[1])
			if len(rng[0]) == 0 || len(rng[1]) == 0 {
				return 0, fmt.Errorf("invalid MOVEM range: %s", p)
			}

			if (rng[0][0] == 'd' && rng[1][0] == 'a') || (rng[0][0] == 'a' && rng[1][0] == 'd') {
				return 0, fmt.Errorf("MOVEM range cannot cross Dn/An groups: %s", p)
			}

			start, err1 := parseRegIndex(rng[0])
			end, err2 := parseRegIndex(rng[1])
			if err1 != nil || err2 != nil {
				return 0, fmt.Errorf("invalid MOVEM range: %s", p)
			}
			if start > end {
				start, end = end, start
			}
			for i := start; i <= end; i++ {
				mask |= 1 << i
			}
		} else {
			idx, err := parseRegIndex(p)
			if err != nil {
				return 0, fmt.Errorf("invalid MOVEM register: %s", p)
			}
			mask |= 1 << idx
		}
	}

	if mask == 0 {
		return 0, fmt.Errorf("empty MOVEM register list")
	}

	return mask, nil
}

// Parse register name (e.g. "d0", "a6")
func parseRegIndex(reg string) (int, error) {
	reg = strings.TrimSpace(strings.ToLower(reg))
	if reg == "sp" {
		return 8 + 7, nil // SP is an alias for A7
	}
	if len(reg) < 2 {
		return 0, fmt.Errorf("invalid register name: %s", reg)
	}

	numStr := reg[1:]
	num, err := strconv.Atoi(numStr)
	if err != nil || num < 0 || num > 7 {
		return 0, fmt.Errorf("invalid register number: %s", reg)
	}

	switch reg[0] {
	case 'd':
		return num, nil
	case 'a':
		return num + 8, nil
	default:
		return 0, fmt.Errorf("invalid register type: %s", reg)
	}
}
