package cpu

import "fmt"

// opTRAP handles the TRAP instruction.
// Format: 0100 1110 0100 <vector>
func (c *CPU) opTRAP(inst *DecodedInstruction) error {
	// The trap vector is stored in the lower 4 bits of the opcode.
	vector := inst.DstReg
	// TRAP #15 halts the VM cleanly.
	if vector == 15 {
		c.Running = false
		return nil
	}
	return fmt.Errorf("unimplemented TRAP vector #%d", vector)
}
