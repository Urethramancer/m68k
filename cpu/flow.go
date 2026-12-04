package cpu

import "fmt"

// opRTS handles the RTS (Return from Subroutine) instruction.
// Format: 0100 1110 0111 0101 (4E75)
func (c *CPU) opRTS(inst *DecodedInstruction) error {
	// Get the current stack pointer (A7).
	sp := c.A[7]
	// Read the return address (a long word) from the stack.
	returnAddr, err := c.readMemU32(sp)
	if err != nil {
		return fmt.Errorf("RTS failed to read stack at 0x%08X: %w", sp, err)
	}
	// Pop the address off the stack by incrementing the stack pointer.
	c.A[7] += 4
	// Set the Program Counter to the return address.
	c.PC = returnAddr
	return nil
}
