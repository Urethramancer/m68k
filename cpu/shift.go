package cpu

import "fmt"

// Shift/rotate operation kinds encoded in bits 4..3 (register) or 10..9 (memory).
const (
	shiftAS  uint16 = 0 // ASL / ASR
	shiftLS  uint16 = 1 // LSL / LSR
	shiftROX uint16 = 2 // ROXL / ROXR
	shiftRO  uint16 = 3 // ROL / ROR
)

// decodeShiftRotate decodes all 0xE000..0xEFFF shift and rotate instructions.
func (c *CPU) decodeShiftRotate(opcode uint16, inst *DecodedInstruction) (*DecodedInstruction, error) {
	sizeBits := (opcode >> 6) & 0b11
	dirLeft := (opcode & 0x0100) != 0

	if sizeBits == 0b11 {
		// Memory shift/rotate: 1110 0 <type:2> <dr:1> 11 <ea:6> (always word, count 1).
		if (opcode & 0x0800) != 0 {
			return nil, fmt.Errorf("unknown shift/rotate opcode: %04X", opcode)
		}
		inst.Size = SizeWord
		inst.OpMode = ((opcode >> 9) & 0x3) | (boolBit(dirLeft) << 2)
		inst.DstMode = (opcode >> 3) & 0x7
		inst.DstReg = opcode & 0x7
		inst.Handler = (*CPU).opShiftMem
		return inst, nil
	}

	switch sizeBits {
	case 0b00:
		inst.Size = SizeByte
	case 0b01:
		inst.Size = SizeWord
	case 0b10:
		inst.Size = SizeLong
	}

	kind := (opcode >> 3) & 0x3
	regCount := (opcode & 0x0020) != 0
	inst.OpMode = kind | (boolBit(dirLeft) << 2) | (boolBit(regCount) << 3)
	inst.SrcReg = (opcode >> 9) & 0x7
	inst.DstReg = opcode & 0x7
	inst.Handler = (*CPU).opShiftReg
	return inst, nil
}

func boolBit(b bool) uint16 {
	if b {
		return 1
	}
	return 0
}

func (c *CPU) opShiftReg(inst *DecodedInstruction) error {
	kind := inst.OpMode & 0x3
	dirLeft := (inst.OpMode & 0x4) != 0
	regCount := (inst.OpMode & 0x8) != 0

	var count uint32
	if regCount {
		count = c.D[inst.SrcReg] & 63
	} else {
		count = uint32(inst.SrcReg)
		if count == 0 {
			count = 8
		}
	}

	val, err := c.GetOperand(ModeData, inst.DstReg, inst.Size)
	if err != nil {
		return err
	}
	res := c.performShift(val, count, inst.Size, kind, dirLeft)
	return c.PutOperand(ModeData, inst.DstReg, inst.Size, res)
}

func (c *CPU) opShiftMem(inst *DecodedInstruction) error {
	kind := inst.OpMode & 0x3
	dirLeft := (inst.OpMode & 0x4) != 0

	ea, err := c.resolveAlterableEA(inst.DstMode, inst.DstReg, SizeWord)
	if err != nil {
		return fmt.Errorf("shift/rotate failed to resolve EA: %w", err)
	}
	if ea.isReg {
		return fmt.Errorf("memory shift/rotate destination must be memory alterable")
	}
	val, err := c.readResolvedEA(ea, SizeWord)
	if err != nil {
		return err
	}
	res := c.performShift(val, 1, SizeWord, kind, dirLeft)
	return c.writeResolvedEA(ea, SizeWord, res)
}

// performShift executes a shift or rotate with exact MC68000 XNZVC semantics.
func (c *CPU) performShift(val, count uint32, size Size, kind uint16, dirLeft bool) uint32 {
	var width uint32
	var mask, msb uint32
	switch size {
	case SizeByte:
		width, mask, msb = 8, 0xFF, 0x80
	case SizeWord:
		width, mask, msb = 16, 0xFFFF, 0x8000
	default:
		width, mask, msb = 32, 0xFFFFFFFF, 0x80000000
	}

	v := val & mask

	if count == 0 {
		// Count == 0: X is unaffected, V is cleared, N/Z reflect value.
		// C is cleared for AS/LS/RO, and set equal to X for ROX.
		c.SR &^= (SRV | SRC)
		if kind == shiftROX && (c.SR&SRX) != 0 {
			c.SR |= SRC
		}
		c.setNZ(v, size)
		return v
	}

	lastOut := false
	overflow := false

	switch kind {
	case shiftAS:
		if dirLeft {
			for i := uint32(0); i < count; i++ {
				oldMSB := (v & msb) != 0
				lastOut = oldMSB
				v = (v << 1) & mask
				newMSB := (v & msb) != 0
				if oldMSB != newMSB {
					overflow = true
				}
			}
		} else {
			sign := v & msb
			for i := uint32(0); i < count; i++ {
				lastOut = (v & 1) != 0
				v = (v >> 1) | sign
			}
		}
		c.SR &^= (SRC | SRX | SRV)
		if lastOut {
			c.SR |= SRC | SRX
		}
		if overflow {
			c.SR |= SRV
		}

	case shiftLS:
		if dirLeft {
			for i := uint32(0); i < count; i++ {
				lastOut = (v & msb) != 0
				v = (v << 1) & mask
			}
		} else {
			for i := uint32(0); i < count; i++ {
				lastOut = (v & 1) != 0
				v >>= 1
			}
		}
		c.SR &^= (SRC | SRX | SRV)
		if lastOut {
			c.SR |= SRC | SRX
		}

	case shiftROX:
		xBit := (c.SR & SRX) != 0
		if dirLeft {
			for i := uint32(0); i < count; i++ {
				newX := (v & msb) != 0
				v = (v << 1) & mask
				if xBit {
					v |= 1
				}
				xBit = newX
			}
		} else {
			for i := uint32(0); i < count; i++ {
				newX := (v & 1) != 0
				v >>= 1
				if xBit {
					v |= msb
				}
				xBit = newX
			}
		}
		c.SR &^= (SRC | SRX | SRV)
		if xBit {
			c.SR |= SRC | SRX
		}

	case shiftRO:
		eff := count % width
		if eff == 0 {
			eff = width
		}
		if dirLeft {
			for i := uint32(0); i < eff; i++ {
				lastOut = (v & msb) != 0
				v = (v << 1) & mask
				if lastOut {
					v |= 1
				}
			}
		} else {
			for i := uint32(0); i < eff; i++ {
				lastOut = (v & 1) != 0
				v >>= 1
				if lastOut {
					v |= msb
				}
			}
		}
		// ROL/ROR leave X unaffected, clear V, and set C to the last bit rotated out.
		c.SR &^= (SRC | SRV)
		if lastOut {
			c.SR |= SRC
		}
	}

	c.setNZ(v, size)
	return v
}
