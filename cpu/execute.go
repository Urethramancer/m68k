package cpu

import (
	"errors"
	"fmt"
)

// Execute fetches, decodes, and executes a single instruction.
func (c *CPU) Execute() error {
	if !c.Running {
		return nil
	}

	// Fetch
	pcBefore := c.PC
	opcode, err := c.readMemU16(c.PC)
	if err != nil {
		if errors.Is(err, errAddressError) {
			return c.dispatchException(VecAddressError, pcBefore, fmt.Errorf("fetch failed: %w", err))
		}
		return fmt.Errorf("fetch failed: %w", err)
	}
	c.PC += 2

	// Decode
	inst, err := c.Decode(opcode)
	if err != nil {
		c.PC = pcBefore
		return fmt.Errorf("decode failed: %w", err)
	}

	if inst.Handler == nil {
		c.PC = pcBefore
		return fmt.Errorf("no handler for opcode %04X", opcode)
	}

	// Execute
	err = inst.Handler(c, inst)
	if err != nil {
		var illErr illegalVecError
		if errors.As(err, &illErr) {
			c.PC = pcBefore
			return c.dispatchException(illErr.vector, pcBefore, fmt.Errorf("execution failed for opcode %04X: %w", opcode, err))
		}
		if errors.Is(err, errPrivilegeViolation) {
			c.PC = pcBefore
			return c.dispatchException(VecPrivilege, pcBefore, fmt.Errorf("execution failed for opcode %04X: %w", opcode, err))
		}
		if errors.Is(err, errAddressError) {
			c.PC = pcBefore
			return c.dispatchException(VecAddressError, pcBefore, fmt.Errorf("execution failed for opcode %04X: %w", opcode, err))
		}
		return fmt.Errorf("execution failed for opcode %04X: %w", opcode, err)
	}

	return nil
}
