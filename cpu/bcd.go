package cpu

import "fmt"

// bcdAdd performs MC68000 packed BCD addition (dst + src + X) and updates X, C, and Z.
func (c *CPU) bcdAdd(src, dst uint8) uint8 {
	x := uint16(0)
	if (c.SR & SRX) != 0 {
		x = 1
	}
	lo := uint16(src&0x0F) + uint16(dst&0x0F) + x
	res := uint16(src) + uint16(dst) + x
	if lo > 9 {
		res += 6
	}
	carry := false
	if (res & 0x3F0) > 0x90 {
		res += 0x60
		carry = true
	}
	out := uint8(res)

	c.SR &^= (SRC | SRX)
	if carry {
		c.SR |= SRC | SRX
	}
	// On MC68000, BCD instructions clear Z if non-zero and leave Z unchanged if zero.
	if out != 0 {
		c.SR &^= SRZ
	}
	return out
}

// bcdSub performs MC68000 packed BCD subtraction (dst - src - X) and updates X, C, and Z.
func (c *CPU) bcdSub(src, dst uint8) uint8 {
	x := 0
	if (c.SR & SRX) != 0 {
		x = 1
	}
	lo := int(dst&0x0F) - int(src&0x0F) - x
	res := int(dst) - int(src) - x
	if lo < 0 {
		res -= 6
	}
	borrow := false
	if res < 0 {
		res -= 0x60
		borrow = true
	}
	out := uint8(res)

	c.SR &^= (SRC | SRX)
	if borrow {
		c.SR |= SRC | SRX
	}
	if out != 0 {
		c.SR &^= SRZ
	}
	return out
}

// opABCD handles ABCD Dx,Dy and ABCD -(Ax),-(Ay).
func (c *CPU) opABCD(inst *DecodedInstruction) error {
	if inst.OpMode == 0 {
		src := uint8(c.D[inst.SrcReg])
		dst := uint8(c.D[inst.DstReg])
		res := c.bcdAdd(src, dst)
		c.D[inst.DstReg] = (c.D[inst.DstReg] & 0xFFFFFF00) | uint32(res)
		return nil
	}
	srcVal, err := c.GetOperand(ModeAddrPreDec, inst.SrcReg, SizeByte)
	if err != nil {
		return fmt.Errorf("ABCD failed to read source: %w", err)
	}
	ea, err := c.resolveAlterableEA(ModeAddrPreDec, inst.DstReg, SizeByte)
	if err != nil {
		return fmt.Errorf("ABCD failed to resolve destination: %w", err)
	}
	dstVal, err := c.readResolvedEA(ea, SizeByte)
	if err != nil {
		return fmt.Errorf("ABCD failed to read destination: %w", err)
	}
	res := c.bcdAdd(uint8(srcVal), uint8(dstVal))
	return c.writeResolvedEA(ea, SizeByte, uint32(res))
}

// opSBCD handles SBCD Dx,Dy and SBCD -(Ax),-(Ay).
func (c *CPU) opSBCD(inst *DecodedInstruction) error {
	if inst.OpMode == 0 {
		src := uint8(c.D[inst.SrcReg])
		dst := uint8(c.D[inst.DstReg])
		res := c.bcdSub(src, dst)
		c.D[inst.DstReg] = (c.D[inst.DstReg] & 0xFFFFFF00) | uint32(res)
		return nil
	}
	srcVal, err := c.GetOperand(ModeAddrPreDec, inst.SrcReg, SizeByte)
	if err != nil {
		return fmt.Errorf("SBCD failed to read source: %w", err)
	}
	ea, err := c.resolveAlterableEA(ModeAddrPreDec, inst.DstReg, SizeByte)
	if err != nil {
		return fmt.Errorf("SBCD failed to resolve destination: %w", err)
	}
	dstVal, err := c.readResolvedEA(ea, SizeByte)
	if err != nil {
		return fmt.Errorf("SBCD failed to read destination: %w", err)
	}
	res := c.bcdSub(uint8(srcVal), uint8(dstVal))
	return c.writeResolvedEA(ea, SizeByte, uint32(res))
}

// opNBCD handles NBCD <ea> (0 - dst - X in BCD).
func (c *CPU) opNBCD(inst *DecodedInstruction) error {
	ea, err := c.resolveAlterableEA(inst.DstMode, inst.DstReg, SizeByte)
	if err != nil {
		return fmt.Errorf("NBCD failed to resolve destination: %w", err)
	}
	if ea.isReg && ea.isAddr {
		return fmt.Errorf("NBCD destination cannot be An")
	}
	dstVal, err := c.readResolvedEA(ea, SizeByte)
	if err != nil {
		return fmt.Errorf("NBCD failed to read destination: %w", err)
	}
	res := c.bcdSub(uint8(dstVal), 0)
	return c.writeResolvedEA(ea, SizeByte, uint32(res))
}
