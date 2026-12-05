package cpu

import (
	"errors"
	"fmt"
)

// Standard MC68000 exception vector numbers.
const (
	VecResetSSP     uint8 = 0
	VecResetPC      uint8 = 1
	VecBusError     uint8 = 2
	VecAddressError uint8 = 3
	VecIllegal      uint8 = 4
	VecZeroDivide   uint8 = 5
	VecCHK          uint8 = 6
	VecTRAPV        uint8 = 7
	VecPrivilege    uint8 = 8
	VecTrace        uint8 = 9
	VecLineA        uint8 = 10
	VecLineF        uint8 = 11
	VecTRAPBase     uint8 = 32 // Vectors 32..47 for TRAP #0..#15
)

var errAddressError = errors.New("address error")

// Reset loads the initial SSP (vector 0) and PC (vector 1) from the vector
// table and enters supervisor mode with interrupt priority level 7.
func (c *CPU) Reset() error {
	ssp, err := c.readMemU32(uint32(VecResetSSP) * 4)
	if err != nil {
		return fmt.Errorf("reset failed reading initial SSP: %w", err)
	}
	pc, err := c.readMemU32(uint32(VecResetPC) * 4)
	if err != nil {
		return fmt.Errorf("reset failed reading initial PC: %w", err)
	}
	c.SR = SRS | SRI
	c.SSP = ssp
	c.A[7] = ssp
	c.PC = pc
	return nil
}

// dispatchException vectors through the MC68000 exception table at vector*4,
// pushing the standard 6-byte exception frame (PC then SR) onto the supervisor
// stack and entering supervisor mode. If no handler is installed at the vector
// (entry == 0), it returns fallbackErr (or halts cleanly for TRAP #15).
func (c *CPU) dispatchException(vector uint8, returnPC uint32, fallbackErr error) error {
	vecAddr := uint32(vector) * 4
	handler, err := c.readMemU32(vecAddr)
	if err != nil || handler == 0 {
		if vector == VecTRAPBase+15 {
			c.Running = false
			return nil
		}
		if fallbackErr != nil {
			return fallbackErr
		}
		return fmt.Errorf("unhandled exception vector %d (0x%03X)", vector, vecAddr)
	}
	if handler&1 != 0 {
		return fmt.Errorf("%w: odd exception vector %d handler 0x%08X", errAddressError, vector, handler)
	}

	oldSR := c.SR
	// Enter supervisor mode (swapping A7 from USP to SSP if currently in user mode)
	// and clear the trace flag.
	c.setSR((oldSR | SRS) &^ SRT)

	// Push 32-bit return PC, then 16-bit old SR onto the supervisor stack (A7).
	if err := c.writeMemU32(c.A[7]-4, returnPC); err != nil {
		return fmt.Errorf("exception vector %d stack push PC failed: %w", vector, err)
	}
	c.A[7] -= 4

	if err := c.writeMemU16(c.A[7]-2, oldSR); err != nil {
		return fmt.Errorf("exception vector %d stack push SR failed: %w", vector, err)
	}
	c.A[7] -= 2

	c.PC = handler
	return nil
}

// opRTE handles RTE (0x4E73): pops SR and PC from the supervisor stack and
// restores the previous privilege mode (swapping A7 back to USP if returning
// to user mode).
func (c *CPU) opRTE(_ *DecodedInstruction) error {
	if (c.SR & SRS) == 0 {
		return errPrivilegeViolation
	}
	newSR, err := c.readMemU16(c.A[7])
	if err != nil {
		return fmt.Errorf("RTE failed to pop SR: %w", err)
	}
	newPC, err := c.readMemU32(c.A[7] + 2)
	if err != nil {
		return fmt.Errorf("RTE failed to pop PC: %w", err)
	}
	c.A[7] += 6
	c.setSR(newSR)
	c.PC = newPC
	return nil
}

// opTRAPV handles TRAPV (0x4E76): traps via vector 7 if V is set.
func (c *CPU) opTRAPV(_ *DecodedInstruction) error {
	if (c.SR & SRV) == 0 {
		return nil
	}
	return c.dispatchException(VecTRAPV, c.PC, fmt.Errorf("TRAPV overflow trap"))
}

// opCHK handles CHK.W <ea>,Dn: traps via vector 6 if Dn < 0 or Dn > <ea>.
func (c *CPU) opCHK(inst *DecodedInstruction) error {
	if inst.SrcMode == ModeAddr {
		return fmt.Errorf("CHK source cannot be An")
	}
	boundVal, err := c.GetOperand(inst.SrcMode, inst.SrcReg, SizeWord)
	if err != nil {
		return fmt.Errorf("CHK failed to read bound: %w", err)
	}
	val := int16(c.D[inst.DstReg] & 0xFFFF)
	bound := int16(boundVal & 0xFFFF)

	if val < 0 {
		c.SR |= SRN
		return c.dispatchException(VecCHK, c.PC, fmt.Errorf("CHK exception: %d < 0", val))
	}
	if val > bound {
		c.SR &^= SRN
		return c.dispatchException(VecCHK, c.PC, fmt.Errorf("CHK exception: %d > %d", val, bound))
	}
	return nil
}

// opDIV handles DIVU.W (OpMode==0) and DIVS.W (OpMode==1) with vector 5 on divide-by-zero.
func (c *CPU) opDIV(inst *DecodedInstruction) error {
	if inst.SrcMode == ModeAddr {
		return fmt.Errorf("DIV source cannot be An")
	}
	srcVal, err := c.GetOperand(inst.SrcMode, inst.SrcReg, SizeWord)
	if err != nil {
		return fmt.Errorf("DIV failed to read divisor: %w", err)
	}
	divisor := uint16(srcVal)
	if divisor == 0 {
		return c.dispatchException(VecZeroDivide, c.PC, fmt.Errorf("division by zero"))
	}

	c.SR &^= (SRC | SRV)
	if inst.OpMode == 0 {
		// DIVU: 32-bit unsigned / 16-bit unsigned
		dividend := c.D[inst.DstReg]
		quot := dividend / uint32(divisor)
		rem := dividend % uint32(divisor)
		if quot > 0xFFFF {
			c.SR |= SRV
			return nil
		}
		c.D[inst.DstReg] = (rem << 16) | (quot & 0xFFFF)
		c.setNZ(quot, SizeWord)
		return nil
	}

	// DIVS: 32-bit signed / 16-bit signed
	dividend := int32(c.D[inst.DstReg])
	sdiv := int32(int16(divisor))
	// Avoid Go panic on math.MinInt32 / -1 (overflows 16-bit signed quotient).
	if dividend == -0x80000000 && sdiv == -1 {
		c.SR |= SRV
		return nil
	}
	quot := dividend / sdiv
	rem := dividend % sdiv
	if quot < -32768 || quot > 32767 {
		c.SR |= SRV
		return nil
	}
	c.D[inst.DstReg] = (uint32(uint16(int16(rem))) << 16) | uint32(uint16(int16(quot)))
	c.setNZ(uint32(quot), SizeWord)
	return nil
}

// opIllegal handles ILLEGAL (0x4AFC), Line-A (0xAxxx), and Line-F (0xFxxx).
func (c *CPU) opIllegal(inst *DecodedInstruction) error {
	// Return a sentinel error so Execute dispatches with pcBefore.
	return illegalVecError{vector: uint8(inst.DstReg)}
}

type illegalVecError struct {
	vector uint8
}

func (e illegalVecError) Error() string {
	switch e.vector {
	case VecLineA:
		return "Line-A unimplemented instruction"
	case VecLineF:
		return "Line-F unimplemented instruction"
	default:
		return "illegal instruction"
	}
}
