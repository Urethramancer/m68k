package cpu

import (
	"errors"
	"fmt"
)

var errPrivilegeViolation = errors.New("privilege violation")

const (
	// srMask retains only implemented MC68000 SR bits (T, S, I2..I0, X, N, Z, V, C).
	srMask uint16 = 0xA71F
	// ccrMask retains the low 5 condition-code bits (X, N, Z, V, C).
	ccrMask uint16 = 0x001F
)

// setSR updates SR, masking reserved bits and swapping A7 between USP and SSP
// whenever the supervisor state bit (SRS) transitions.
func (c *CPU) setSR(val uint16) {
	val &= srMask
	oldSuper := (c.SR & SRS) != 0
	newSuper := (val & SRS) != 0
	if oldSuper != newSuper {
		if newSuper {
			c.USP = c.A[7]
			c.A[7] = c.SSP
		} else {
			c.SSP = c.A[7]
			c.A[7] = c.USP
		}
	}
	c.SR = val
}

// setCCR updates the low 5 condition-code bits of SR without altering the upper byte.
func (c *CPU) setCCR(val uint16) {
	c.SR = (c.SR &^ ccrMask) | (val & ccrMask)
}

func (c *CPU) opNOP(_ *DecodedInstruction) error {
	return nil
}

// opMOVEFromSR handles MOVE SR,<ea> (0x40C0-0x40FF).
func (c *CPU) opMOVEFromSR(inst *DecodedInstruction) error {
	ea, err := c.resolveAlterableEA(inst.DstMode, inst.DstReg, SizeWord)
	if err != nil {
		return fmt.Errorf("MOVE from SR failed to resolve destination EA: %w", err)
	}
	if ea.isReg && ea.isAddr {
		return fmt.Errorf("MOVE from SR destination cannot be An")
	}
	return c.writeResolvedEA(ea, SizeWord, uint32(c.SR))
}

// opMOVEToCCR handles MOVE <ea>,CCR (0x44C0-0x44FF).
func (c *CPU) opMOVEToCCR(inst *DecodedInstruction) error {
	if inst.SrcMode == ModeAddr {
		return fmt.Errorf("MOVE to CCR source cannot be An")
	}
	val, err := c.GetOperand(inst.SrcMode, inst.SrcReg, SizeWord)
	if err != nil {
		return fmt.Errorf("MOVE to CCR failed to read source: %w", err)
	}
	c.setCCR(uint16(val))
	return nil
}

// opMOVEToSR handles MOVE <ea>,SR (0x46C0-0x46FF, privileged).
func (c *CPU) opMOVEToSR(inst *DecodedInstruction) error {
	if (c.SR & SRS) == 0 {
		return errPrivilegeViolation
	}
	if inst.SrcMode == ModeAddr {
		return fmt.Errorf("MOVE to SR source cannot be An")
	}
	val, err := c.GetOperand(inst.SrcMode, inst.SrcReg, SizeWord)
	if err != nil {
		return fmt.Errorf("MOVE to SR failed to read source: %w", err)
	}
	c.setSR(uint16(val))
	return nil
}

// opMOVEUSP handles MOVE An,USP (0x4E60-0x4E67) and MOVE USP,An (0x4E68-0x4E6F).
func (c *CPU) opMOVEUSP(inst *DecodedInstruction) error {
	if (c.SR & SRS) == 0 {
		return errPrivilegeViolation
	}
	if inst.OpMode == 0 {
		// MOVE An, USP
		c.USP = c.A[inst.SrcReg]
	} else {
		// MOVE USP, An
		c.A[inst.DstReg] = c.USP
	}
	return nil
}

// opImmCCR handles ORI/ANDI/EORI #imm,CCR.
func (c *CPU) opImmCCR(inst *DecodedInstruction) error {
	w, err := c.readMemU16(c.PC)
	if err != nil {
		return err
	}
	c.PC += 2
	imm := w & ccrMask
	ccr := c.SR & ccrMask
	switch inst.OpMode {
	case 0: // ORI
		ccr |= imm
	case 1: // ANDI
		ccr &= imm
	case 2: // EORI
		ccr ^= imm
	}
	c.setCCR(ccr)
	return nil
}

// opImmSR handles ORI/ANDI/EORI #imm,SR (privileged).
func (c *CPU) opImmSR(inst *DecodedInstruction) error {
	if (c.SR & SRS) == 0 {
		return errPrivilegeViolation
	}
	w, err := c.readMemU16(c.PC)
	if err != nil {
		return err
	}
	c.PC += 2
	sr := c.SR
	switch inst.OpMode {
	case 0: // ORI
		sr |= w
	case 1: // ANDI
		sr &= w
	case 2: // EORI
		sr ^= w
	}
	c.setSR(sr)
	return nil
}
