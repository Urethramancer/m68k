package cpu

import "fmt"

// opTRAP handles the TRAP instruction.
// Format: 0100 1110 0100 <vector>
func (c *CPU) opTRAP(inst *DecodedInstruction) error {
	// The trap vector is stored in the lower 4 bits of the opcode.
	vector := uint8(inst.DstReg & 0xF)
	return c.dispatchException(VecTRAPBase+vector, c.PC, fmt.Errorf("unimplemented TRAP vector #%d", vector))
}
