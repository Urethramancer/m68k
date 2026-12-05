package cpu

import "fmt"

// opADD handles the ADD instruction.
// This function calculates the result and then calls a helper to set the flags.
func (c *CPU) opADD(inst *DecodedInstruction) error {
	// OpMode is bits 8..6 (0..7); bit 2 (0x4) selects direction:
	// 0: Dn = Dn + <ea>
	// 1: <ea> = <ea> + Dn
	if inst.OpMode&0x4 == 0 {
		dst, err := c.GetOperand(ModeData, inst.DstReg, inst.Size)
		if err != nil {
			return fmt.Errorf("ADD failed to get destination operand: %w", err)
		}
		src, err := c.GetOperand(inst.SrcMode, inst.SrcReg, inst.Size)
		if err != nil {
			return fmt.Errorf("ADD failed to get source operand: %w", err)
		}
		result := dst + src
		c.setFlagsArith(src, dst, result, inst.Size)
		if err := c.PutOperand(ModeData, inst.DstReg, inst.Size, result); err != nil {
			return fmt.Errorf("ADD failed to put result: %w", err)
		}
		return nil
	}

	// Direction is to <ea>: resolve EA once so extension words and (An)+/-(An) are not double-stepped.
	ea, err := c.resolveAlterableEA(inst.SrcMode, inst.SrcReg, inst.Size)
	if err != nil {
		return fmt.Errorf("ADD failed to resolve destination EA: %w", err)
	}
	dst, err := c.readResolvedEA(ea, inst.Size)
	if err != nil {
		return fmt.Errorf("ADD failed to read destination operand: %w", err)
	}
	src, err := c.GetOperand(ModeData, inst.DstReg, inst.Size)
	if err != nil {
		return fmt.Errorf("ADD failed to get source operand: %w", err)
	}
	result := dst + src
	c.setFlagsArith(src, dst, result, inst.Size)
	if err := c.writeResolvedEA(ea, inst.Size, result); err != nil {
		return fmt.Errorf("ADD failed to put result: %w", err)
	}
	return nil
}

// opADDQ handles the ADDQ (Add Quick) instruction.
// Format: 0101 <data> 0 <size> <ea>
func (c *CPU) opADDQ(inst *DecodedInstruction) error {
	// The immediate value (1-8) was stored in SrcReg by the decoder.
	src := uint32(inst.SrcReg)

	// On MC68000, ADDQ to an address register operates on the entire 32-bit An
	// regardless of .W/.L size and does not affect condition codes.
	if inst.DstMode == ModeAddr {
		if inst.Size == SizeByte {
			return fmt.Errorf("ADDQ.B to address register A%d is illegal", inst.DstReg)
		}
		c.A[inst.DstReg] += src
		return nil
	}

	ea, err := c.resolveAlterableEA(inst.DstMode, inst.DstReg, inst.Size)
	if err != nil {
		return fmt.Errorf("ADDQ failed to resolve destination EA: %w", err)
	}
	dst, err := c.readResolvedEA(ea, inst.Size)
	if err != nil {
		return fmt.Errorf("ADDQ failed to get destination operand: %w", err)
	}

	result := dst + src
	c.setFlagsArith(src, dst, result, inst.Size)

	if err := c.writeResolvedEA(ea, inst.Size, result); err != nil {
		return fmt.Errorf("ADDQ failed to put result: %w", err)
	}
	return nil
}

// opSUB handles the SUB instruction.
func (c *CPU) opSUB(inst *DecodedInstruction) error {
	if inst.OpMode&0x4 == 0 {
		dst, err := c.GetOperand(ModeData, inst.DstReg, inst.Size)
		if err != nil {
			return fmt.Errorf("SUB failed to get destination operand: %w", err)
		}
		src, err := c.GetOperand(inst.SrcMode, inst.SrcReg, inst.Size)
		if err != nil {
			return fmt.Errorf("SUB failed to get source operand: %w", err)
		}
		result := dst - src
		c.setFlagsSub(src, dst, result, inst.Size)
		if err := c.PutOperand(ModeData, inst.DstReg, inst.Size, result); err != nil {
			return fmt.Errorf("SUB failed to put result: %w", err)
		}
		return nil
	}

	ea, err := c.resolveAlterableEA(inst.SrcMode, inst.SrcReg, inst.Size)
	if err != nil {
		return fmt.Errorf("SUB failed to resolve destination EA: %w", err)
	}
	dst, err := c.readResolvedEA(ea, inst.Size)
	if err != nil {
		return fmt.Errorf("SUB failed to read destination operand: %w", err)
	}
	src, err := c.GetOperand(ModeData, inst.DstReg, inst.Size)
	if err != nil {
		return fmt.Errorf("SUB failed to get source operand: %w", err)
	}
	result := dst - src
	c.setFlagsSub(src, dst, result, inst.Size)
	if err := c.writeResolvedEA(ea, inst.Size, result); err != nil {
		return fmt.Errorf("SUB failed to put result: %w", err)
	}
	return nil
}

// opSUBQ handles the SUBQ (Subtract Quick) instruction.
func (c *CPU) opSUBQ(inst *DecodedInstruction) error {
	src := uint32(inst.SrcReg)

	// On MC68000, SUBQ to An operates on all 32 bits and does not affect CCR.
	if inst.DstMode == ModeAddr {
		if inst.Size == SizeByte {
			return fmt.Errorf("SUBQ.B to address register A%d is illegal", inst.DstReg)
		}
		c.A[inst.DstReg] -= src
		return nil
	}

	ea, err := c.resolveAlterableEA(inst.DstMode, inst.DstReg, inst.Size)
	if err != nil {
		return fmt.Errorf("SUBQ failed to resolve destination EA: %w", err)
	}
	dst, err := c.readResolvedEA(ea, inst.Size)
	if err != nil {
		return fmt.Errorf("SUBQ failed to get destination operand: %w", err)
	}

	result := dst - src
	c.setFlagsSub(src, dst, result, inst.Size)

	if err := c.writeResolvedEA(ea, inst.Size, result); err != nil {
		return fmt.Errorf("SUBQ failed to put result: %w", err)
	}
	return nil
}

// opADDA handles ADDA.W / ADDA.L (no condition codes affected).
func (c *CPU) opADDA(inst *DecodedInstruction) error {
	src, err := c.GetOperand(inst.SrcMode, inst.SrcReg, inst.Size)
	if err != nil {
		return fmt.Errorf("ADDA failed to get source operand: %w", err)
	}
	if inst.Size == SizeWord {
		src = uint32(signExtend16(uint16(src)))
	}
	c.A[inst.DstReg] += src
	return nil
}

// opSUBA handles SUBA.W / SUBA.L (no condition codes affected).
func (c *CPU) opSUBA(inst *DecodedInstruction) error {
	src, err := c.GetOperand(inst.SrcMode, inst.SrcReg, inst.Size)
	if err != nil {
		return fmt.Errorf("SUBA failed to get source operand: %w", err)
	}
	if inst.Size == SizeWord {
		src = uint32(signExtend16(uint16(src)))
	}
	c.A[inst.DstReg] -= src
	return nil
}

// opADDX handles ADDX Dx,Dy and ADDX -(Ax),-(Ay).
func (c *CPU) opADDX(inst *DecodedInstruction) error {
	x := uint32(0)
	if (c.SR & SRX) != 0 {
		x = 1
	}
	if inst.OpMode == 0 {
		src, err := c.GetOperand(ModeData, inst.SrcReg, inst.Size)
		if err != nil {
			return err
		}
		dst, err := c.GetOperand(ModeData, inst.DstReg, inst.Size)
		if err != nil {
			return err
		}
		res := c.setFlagsAddX(src, dst, x, inst.Size)
		return c.PutOperand(ModeData, inst.DstReg, inst.Size, res)
	}

	src, err := c.GetOperand(ModeAddrPreDec, inst.SrcReg, inst.Size)
	if err != nil {
		return fmt.Errorf("ADDX failed to read source: %w", err)
	}
	ea, err := c.resolveAlterableEA(ModeAddrPreDec, inst.DstReg, inst.Size)
	if err != nil {
		return fmt.Errorf("ADDX failed to resolve destination: %w", err)
	}
	dst, err := c.readResolvedEA(ea, inst.Size)
	if err != nil {
		return fmt.Errorf("ADDX failed to read destination: %w", err)
	}
	res := c.setFlagsAddX(src, dst, x, inst.Size)
	return c.writeResolvedEA(ea, inst.Size, res)
}

// opSUBX handles SUBX Dx,Dy and SUBX -(Ax),-(Ay).
func (c *CPU) opSUBX(inst *DecodedInstruction) error {
	x := uint32(0)
	if (c.SR & SRX) != 0 {
		x = 1
	}
	if inst.OpMode == 0 {
		src, err := c.GetOperand(ModeData, inst.SrcReg, inst.Size)
		if err != nil {
			return err
		}
		dst, err := c.GetOperand(ModeData, inst.DstReg, inst.Size)
		if err != nil {
			return err
		}
		res := c.setFlagsSubX(src, dst, x, inst.Size)
		return c.PutOperand(ModeData, inst.DstReg, inst.Size, res)
	}

	src, err := c.GetOperand(ModeAddrPreDec, inst.SrcReg, inst.Size)
	if err != nil {
		return fmt.Errorf("SUBX failed to read source: %w", err)
	}
	ea, err := c.resolveAlterableEA(ModeAddrPreDec, inst.DstReg, inst.Size)
	if err != nil {
		return fmt.Errorf("SUBX failed to resolve destination: %w", err)
	}
	dst, err := c.readResolvedEA(ea, inst.Size)
	if err != nil {
		return fmt.Errorf("SUBX failed to read destination: %w", err)
	}
	res := c.setFlagsSubX(src, dst, x, inst.Size)
	return c.writeResolvedEA(ea, inst.Size, res)
}
