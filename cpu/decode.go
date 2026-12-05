package cpu

import "fmt"

// DecodedInstruction holds the parsed details of a single machine code instruction.
// It is the intermediate representation passed from the decoder to the executor.
type DecodedInstruction struct {
	// Handler is the function that will execute this instruction.
	Handler func(*CPU, *DecodedInstruction) error
	// Size is the operation size (.b, .w, .l).
	Size Size
	// SrcMode and SrcReg define the source effective address (EA).
	SrcMode, SrcReg uint16
	// DstMode and DstReg define the destination effective address (EA).
	DstMode, DstReg uint16
	// OpMode is used by some instructions (like ADD/SUB) for direction and size bits.
	OpMode uint16
}

// Decode parses a 16-bit opcode and returns a structured instruction.
func (c *CPU) Decode(opcode uint16) (*DecodedInstruction, error) {
	inst := &DecodedInstruction{}

	// Switch on the top 4 bits of the opcode, which is a common way
	// to group M68k instructions.
	switch opcode >> 12 {
	case 0b0000: // Immediate / Bit / MOVEP
		switch opcode {
		case OPORItoCCR:
			inst.Handler = (*CPU).opImmCCR
			inst.OpMode = 0
			return inst, nil
		case OPORItoSR:
			inst.Handler = (*CPU).opImmSR
			inst.OpMode = 0
			return inst, nil
		case OPANDItoCCR:
			inst.Handler = (*CPU).opImmCCR
			inst.OpMode = 1
			return inst, nil
		case OPANDItoSR:
			inst.Handler = (*CPU).opImmSR
			inst.OpMode = 1
			return inst, nil
		case OPEORItoCCR:
			inst.Handler = (*CPU).opImmCCR
			inst.OpMode = 2
			return inst, nil
		case OPEORItoSR:
			inst.Handler = (*CPU).opImmSR
			inst.OpMode = 2
			return inst, nil
		}
	case 0b0001, 0b0010, 0b0011: // MOVE
		return c.decodeMove(opcode, inst)
	case 0b0101: // ADDQ, SUBQ
		return c.decodeAddqSubq(opcode, inst)
	case 0b0111: // MOVEQ
		return c.decodeMoveq(opcode, inst)
	case 0b1000: // OR / DIVU / DIVS / SBCD
		if (opcode & 0x01F0) == 0x0100 {
			inst.Handler = (*CPU).opSBCD
			inst.Size = SizeByte
			inst.DstReg = (opcode >> 9) & 0x7
			inst.SrcReg = opcode & 0x7
			inst.OpMode = (opcode >> 3) & 0x1
			return inst, nil
		}
		if (opcode & 0x00C0) == 0x00C0 {
			inst.Handler = (*CPU).opDIV
			inst.Size = SizeWord
			inst.OpMode = (opcode >> 8) & 0x1 // 0 = DIVU, 1 = DIVS
			inst.DstReg = (opcode >> 9) & 0x7
			inst.SrcMode = (opcode >> 3) & 0x7
			inst.SrcReg = opcode & 0x7
			return inst, nil
		}
	case 0b1001: // SUB, SUBA, SUBX
		return c.decodeAddSub(opcode, inst, true)
	case 0b1010: // Line-A unimplemented instruction (vector 10)
		inst.Handler = (*CPU).opIllegal
		inst.DstReg = uint16(VecLineA)
		return inst, nil
	case 0b1100: // AND / MULU / MULS / EXG / ABCD
		if (opcode & 0x01F0) == 0x0100 {
			inst.Handler = (*CPU).opABCD
			inst.Size = SizeByte
			inst.DstReg = (opcode >> 9) & 0x7
			inst.SrcReg = opcode & 0x7
			inst.OpMode = (opcode >> 3) & 0x1
			return inst, nil
		}
	case 0b1101: // ADD, ADDA, ADDX
		return c.decodeAddSub(opcode, inst, false)
	case 0b1110: // Shifts & Rotates
		return c.decodeShiftRotate(opcode, inst)
	case 0b1111: // Line-F unimplemented instruction (vector 11)
		inst.Handler = (*CPU).opIllegal
		inst.DstReg = uint16(VecLineF)
		return inst, nil
	case 0b0100: // Miscellaneous group
		switch {
		case opcode == OPILLEGAL: // ILLEGAL (0x4AFC)
			inst.Handler = (*CPU).opIllegal
			inst.DstReg = uint16(VecIllegal)
			return inst, nil
		case (opcode & 0x01C0) == 0x0180: // CHK.W <ea>,Dn
			inst.Handler = (*CPU).opCHK
			inst.Size = SizeWord
			inst.DstReg = (opcode >> 9) & 0x7
			inst.SrcMode = (opcode >> 3) & 0x7
			inst.SrcReg = opcode & 0x7
			return inst, nil
		case opcode&0xFFC0 == OPMOVEFromSR: // MOVE SR,<ea>
			inst.Handler = (*CPU).opMOVEFromSR
			inst.Size = SizeWord
			inst.DstMode = (opcode >> 3) & 0x7
			inst.DstReg = opcode & 0x7
			return inst, nil
		case opcode&0xFFC0 == OPMOVEToCCR: // MOVE <ea>,CCR
			inst.Handler = (*CPU).opMOVEToCCR
			inst.Size = SizeWord
			inst.SrcMode = (opcode >> 3) & 0x7
			inst.SrcReg = opcode & 0x7
			return inst, nil
		case opcode&0xFFC0 == OPMOVEToSR: // MOVE <ea>,SR
			inst.Handler = (*CPU).opMOVEToSR
			inst.Size = SizeWord
			inst.SrcMode = (opcode >> 3) & 0x7
			inst.SrcReg = opcode & 0x7
			return inst, nil
		case opcode&0xFFC0 == OPNBCD: // NBCD <ea>
			inst.Handler = (*CPU).opNBCD
			inst.Size = SizeByte
			inst.DstMode = (opcode >> 3) & 0x7
			inst.DstReg = opcode & 0x7
			return inst, nil
		case opcode&0xFFF0 == OPTRAP: // TRAP (0x4E40-0x4E4F)
			inst.Handler = (*CPU).opTRAP
			inst.DstReg = opcode & 0xF // The vector number is in the lower 4 bits.
			return inst, nil
		case opcode&0xFFF8 == OPMOVEToUSP: // MOVE An,USP (0x4E60-0x4E67)
			inst.Handler = (*CPU).opMOVEUSP
			inst.OpMode = 0
			inst.SrcReg = opcode & 0x7
			return inst, nil
		case opcode&0xFFF8 == OPMOVEFromUSP: // MOVE USP,An (0x4E68-0x4E6F)
			inst.Handler = (*CPU).opMOVEUSP
			inst.OpMode = 1
			inst.DstReg = opcode & 0x7
			return inst, nil
		case opcode == OPNOP: // NOP (0x4E71)
			inst.Handler = (*CPU).opNOP
			return inst, nil
		case opcode == OPRTE: // RTE (0x4E73)
			inst.Handler = (*CPU).opRTE
			return inst, nil
		case opcode == OPRTS: // RTS (0x4E75)
			inst.Handler = (*CPU).opRTS
			return inst, nil
		case opcode == OPTRAPV: // TRAPV (0x4E76)
			inst.Handler = (*CPU).opTRAPV
			return inst, nil
		}
	}

	return nil, fmt.Errorf("unknown or unimplemented instruction: %04X", opcode)
}

// decodeMove handles the general MOVE and MOVEA instructions.
func (c *CPU) decodeMove(opcode uint16, inst *DecodedInstruction) (*DecodedInstruction, error) {
	sizeBits := (opcode >> 12) & 0b11
	switch sizeBits {
	case 0b01:
		inst.Size = SizeByte
	case 0b11:
		inst.Size = SizeWord
	case 0b10:
		inst.Size = SizeLong
	default:
		return nil, fmt.Errorf("invalid size bits in MOVE opcode %04X", opcode)
	}

	inst.DstMode = (opcode >> 6) & 0x7
	inst.DstReg = (opcode >> 9) & 0x7
	inst.SrcMode = (opcode >> 3) & 0x7
	inst.SrcReg = opcode & 0x7

	// A MOVE instruction with an address register as the destination is MOVEA.
	if inst.DstMode == ModeAddr {
		inst.Handler = (*CPU).opMOVEA
	} else {
		inst.Handler = (*CPU).opMOVE
	}
	return inst, nil
}

// decodeMoveq handles the MOVEQ instruction.
func (c *CPU) decodeMoveq(opcode uint16, inst *DecodedInstruction) (*DecodedInstruction, error) {
	if (opcode & 0x0100) != 0 {
		return nil, fmt.Errorf("invalid MOVEQ opcode: %04X", opcode)
	}
	inst.Handler = (*CPU).opMOVEQ
	inst.Size = SizeLong // MOVEQ is always a long operation.
	inst.DstReg = (opcode >> 9) & 0x7
	// The immediate 8-bit value is stored in the lower byte.
	// We'll pass it to the handler via the SrcReg field for convenience.
	inst.SrcReg = opcode & 0xFF
	return inst, nil
}

// decodeAddSub handles ADD/ADDA/ADDX and SUB/SUBA/SUBX instructions.
func (c *CPU) decodeAddSub(opcode uint16, inst *DecodedInstruction, isSub bool) (*DecodedInstruction, error) {
	inst.OpMode = (opcode >> 6) & 0b111 // Captures direction and size bits
	sizeBits := (opcode >> 6) & 0b11
	if sizeBits == 0b11 {
		if isSub {
			inst.Handler = (*CPU).opSUBA
		} else {
			inst.Handler = (*CPU).opADDA
		}
		if (opcode & 0x0100) == 0 {
			inst.Size = SizeWord
		} else {
			inst.Size = SizeLong
		}
		inst.DstReg = (opcode >> 9) & 0x7
		inst.SrcMode = (opcode >> 3) & 0x7
		inst.SrcReg = opcode & 0x7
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

	// ADDX/SUBX have bit 8 = 1 and bits 5-4 = 00.
	if (opcode & 0x0130) == 0x0100 {
		if isSub {
			inst.Handler = (*CPU).opSUBX
		} else {
			inst.Handler = (*CPU).opADDX
		}
		inst.DstReg = (opcode >> 9) & 0x7
		inst.SrcReg = opcode & 0x7
		inst.OpMode = (opcode >> 3) & 0x1 // 0 = Dn, 1 = -(An)
		return inst, nil
	}

	if isSub {
		inst.Handler = (*CPU).opSUB
	} else {
		inst.Handler = (*CPU).opADD
	}
	inst.DstReg = (opcode >> 9) & 0x7
	inst.SrcMode = (opcode >> 3) & 0x7
	inst.SrcReg = opcode & 0x7
	return inst, nil
}

// decodeAddqSubq handles the ADDQ and SUBQ instructions.
func (c *CPU) decodeAddqSubq(opcode uint16, inst *DecodedInstruction) (*DecodedInstruction, error) {
	sizeBits := (opcode >> 6) & 0b11
	switch sizeBits {
	case 0b00:
		inst.Size = SizeByte
	case 0b01:
		inst.Size = SizeWord
	case 0b10:
		inst.Size = SizeLong
	default:
		return nil, fmt.Errorf("unimplemented instruction Scc/DBcc: %04X", opcode)
	}

	// Bit 8 determines ADDQ (0) or SUBQ (1)
	if (opcode>>8)&1 == 0 {
		inst.Handler = (*CPU).opADDQ
	} else {
		inst.Handler = (*CPU).opSUBQ
	}

	// The immediate data (1-8) is in bits 11-9. A value of 0 represents 8.
	data := (opcode >> 9) & 0x7
	if data == 0 {
		data = 8
	}
	inst.SrcReg = data // Pass data to handler via SrcReg
	inst.DstMode = (opcode >> 3) & 0x7
	inst.DstReg = opcode & 0x7
	return inst, nil
}
