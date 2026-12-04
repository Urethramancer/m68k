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
