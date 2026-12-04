package cpu

import "fmt"

// resolvedEA represents a single-evaluated effective address target for
// read-modify-write instructions so extension words and (An)+/-(An) are
// only evaluated once.
type resolvedEA struct {
	isReg  bool
	isAddr bool
	reg    uint16
	addr   uint32
}

func (c *CPU) readSizedMem(addr uint32, size Size) (uint32, error) {
	switch size {
	case SizeByte:
		b, err := c.readMemByte(addr)
		return uint32(b), err
	case SizeWord:
		w, err := c.readMemU16(addr)
		return uint32(w), err
	case SizeLong:
		return c.readMemU32(addr)
	default:
		return 0, fmt.Errorf("invalid size %d for memory read", size)
	}
}

func (c *CPU) writeSizedMem(addr uint32, size Size, value uint32) error {
	switch size {
	case SizeByte:
		return c.writeMemByte(addr, byte(value&0xFF))
	case SizeWord:
		return c.writeMemU16(addr, uint16(value&0xFFFF))
	case SizeLong:
		return c.writeMemU32(addr, value)
	default:
		return fmt.Errorf("invalid size %d for memory write", size)
	}
}

func stepSize(size Size, reg uint16) uint32 {
	inc := uint32(size.Bytes())
	// On MC68000, byte post-increment / pre-decrement on A7 (SP) steps by 2 to keep the stack word-aligned.
	if size == SizeByte && reg == 7 {
		return 2
	}
	return inc
}

func (c *CPU) evalBriefIndexExt(base uint32, ext uint16) uint32 {
	disp := int32(int8(ext & 0xFF))
	idxReg := (ext >> 12) & 7
	var idxVal uint32
	if (ext & 0x8000) != 0 {
		idxVal = c.A[idxReg]
	} else {
		idxVal = c.D[idxReg]
	}
	var signedIdx int32
	if (ext & 0x0800) != 0 {
		signedIdx = int32(idxVal)
	} else {
		signedIdx = signExtend16(uint16(idxVal))
	}
	return uint32(int32(base) + disp + signedIdx)
}

// resolveAlterableEA evaluates an alterable effective address once (advancing PC
// and applying any post-increment / pre-decrement).
func (c *CPU) resolveAlterableEA(mode, reg uint16, size Size) (resolvedEA, error) {
	switch mode {
	case ModeData:
		return resolvedEA{isReg: true, reg: reg}, nil
	case ModeAddr:
		if size == SizeByte {
			return resolvedEA{}, fmt.Errorf("invalid size .B for address register A%d", reg)
		}
		return resolvedEA{isReg: true, isAddr: true, reg: reg}, nil
	case ModeAddrInd:
		return resolvedEA{addr: c.A[reg]}, nil
	case ModeAddrPostInc:
		addr := c.A[reg]
		if err := c.checkAccess(addr, size); err != nil {
			return resolvedEA{}, err
		}
		c.A[reg] += stepSize(size, reg)
		return resolvedEA{addr: addr}, nil
	case ModeAddrPreDec:
		addr := c.A[reg] - stepSize(size, reg)
		if err := c.checkAccess(addr, size); err != nil {
			return resolvedEA{}, err
		}
		c.A[reg] = addr
		return resolvedEA{addr: addr}, nil
	case ModeAddrDisp:
		w, err := c.readMemU16(c.PC)
		if err != nil {
			return resolvedEA{}, err
		}
		c.PC += 2
		addr := uint32(int32(c.A[reg]) + signExtend16(w))
		return resolvedEA{addr: addr}, nil
	case ModeAddrIndex:
		ext, err := c.readMemU16(c.PC)
		if err != nil {
			return resolvedEA{}, err
		}
		c.PC += 2
		return resolvedEA{addr: c.evalBriefIndexExt(c.A[reg], ext)}, nil
	case ModeOther:
		switch reg {
		case RegAbsShort:
			w, err := c.readMemU16(c.PC)
			if err != nil {
				return resolvedEA{}, err
			}
			c.PC += 2
			return resolvedEA{addr: uint32(signExtend16(w)) & 0x00FFFFFF}, nil
		case RegAbsLong:
			addr, err := c.readMemU32(c.PC)
			if err != nil {
				return resolvedEA{}, err
			}
			c.PC += 4
			return resolvedEA{addr: addr}, nil
		default:
			return resolvedEA{}, fmt.Errorf("invalid destination addressing sub-mode %d for mode %d", reg, mode)
		}
	default:
		return resolvedEA{}, fmt.Errorf("unimplemented destination addressing mode %d", mode)
	}
}

func (c *CPU) readResolvedEA(ea resolvedEA, size Size) (uint32, error) {
	if ea.isReg {
		if ea.isAddr {
			if size == SizeWord {
				return c.A[ea.reg] & 0xFFFF, nil
			}
			return c.A[ea.reg], nil
		}
		switch size {
		case SizeByte:
			return c.D[ea.reg] & 0xFF, nil
		case SizeWord:
			return c.D[ea.reg] & 0xFFFF, nil
		case SizeLong:
			return c.D[ea.reg], nil
		default:
			return 0, fmt.Errorf("invalid size for data register D%d", ea.reg)
		}
	}
	return c.readSizedMem(ea.addr, size)
}

func (c *CPU) writeResolvedEA(ea resolvedEA, size Size, value uint32) error {
	if ea.isReg {
		if ea.isAddr {
			switch size {
			case SizeWord:
				c.A[ea.reg] = uint32(signExtend16(uint16(value)))
			case SizeLong:
				c.A[ea.reg] = value
			default:
				return fmt.Errorf("invalid size for address register A%d", ea.reg)
			}
			return nil
		}
		switch size {
		case SizeByte:
			c.D[ea.reg] = (c.D[ea.reg] & 0xFFFFFF00) | (value & 0xFF)
		case SizeWord:
			c.D[ea.reg] = (c.D[ea.reg] & 0xFFFF0000) | (value & 0xFFFF)
		case SizeLong:
			c.D[ea.reg] = value
		default:
			return fmt.Errorf("invalid size for data register D%d", ea.reg)
		}
		return nil
	}
	return c.writeSizedMem(ea.addr, size, value)
}

// GetOperand fetches a value using the specified addressing mode.
// This is the core of resolving the "source" part of an instruction.
func (c *CPU) GetOperand(mode, reg uint16, size Size) (uint32, error) {
	switch mode {
	case ModeData: // Data Register Direct
		val := c.D[reg]
		switch size {
		case SizeByte:
			return val & 0xFF, nil
		case SizeWord:
			return val & 0xFFFF, nil
		case SizeLong:
			return val, nil
		}
	case ModeAddr: // Address Register Direct
		val := c.A[reg]
		switch size {
		case SizeByte:
			return 0, fmt.Errorf("invalid size .B for address register A%d", reg)
		case SizeWord:
			return val & 0xFFFF, nil
		case SizeLong:
			return val, nil
		}
	case ModeAddrInd: // Address Register Indirect
		return c.readSizedMem(c.A[reg], size)
	case ModeAddrPostInc: // Address Register Indirect with Postincrement
		addr := c.A[reg]
		val, err := c.readSizedMem(addr, size)
		if err != nil {
			return 0, err
		}
		c.A[reg] += stepSize(size, reg)
		return val, nil
	case ModeAddrPreDec: // Address Register Indirect with Predecrement
		addr := c.A[reg] - stepSize(size, reg)
		val, err := c.readSizedMem(addr, size)
		if err != nil {
			return 0, err
		}
		c.A[reg] = addr
		return val, nil
	case ModeAddrDisp: // Address Register Indirect with Displacement
		w, err := c.readMemU16(c.PC)
		if err != nil {
			return 0, err
		}
		c.PC += 2
		addr := uint32(int32(c.A[reg]) + signExtend16(w))
		return c.readSizedMem(addr, size)
	case ModeAddrIndex: // Address Register Indirect with Index
		ext, err := c.readMemU16(c.PC)
		if err != nil {
			return 0, err
		}
		c.PC += 2
		addr := c.evalBriefIndexExt(c.A[reg], ext)
		return c.readSizedMem(addr, size)
	case ModeOther: // Miscellaneous modes
		switch reg {
		case RegAbsShort: // Absolute Short
			w, err := c.readMemU16(c.PC)
			if err != nil {
				return 0, err
			}
			c.PC += 2
			addr := uint32(signExtend16(w)) & 0x00FFFFFF
			return c.readSizedMem(addr, size)
		case RegAbsLong: // Absolute Long
			addr, err := c.readMemU32(c.PC)
			if err != nil {
				return 0, err
			}
			c.PC += 4
			return c.readSizedMem(addr, size)
		case RegPCDisp: // Program Counter Indirect with Displacement
			basePC := c.PC
			w, err := c.readMemU16(c.PC)
			if err != nil {
				return 0, err
			}
			c.PC += 2
			addr := uint32(int32(basePC) + signExtend16(w))
			return c.readSizedMem(addr, size)
		case RegPCIndex: // Program Counter Indirect with Index
			basePC := c.PC
			ext, err := c.readMemU16(c.PC)
			if err != nil {
				return 0, err
			}
			c.PC += 2
			addr := c.evalBriefIndexExt(basePC, ext)
			return c.readSizedMem(addr, size)
		case RegImmediate: // Immediate
			switch size {
			case SizeByte:
				w, err := c.readMemU16(c.PC)
				if err != nil {
					return 0, err
				}
				c.PC += 2
				return uint32(w & 0xFF), nil
			case SizeWord:
				w, err := c.readMemU16(c.PC)
				if err != nil {
					return 0, err
				}
				c.PC += 2
				return uint32(w), nil
			case SizeLong:
				v, err := c.readMemU32(c.PC)
				if err != nil {
					return 0, err
				}
				c.PC += 4
				return v, nil
			}
		default:
			return 0, fmt.Errorf("unimplemented source addressing sub-mode %d for mode %d", reg, mode)
		}
	default:
		return 0, fmt.Errorf("unimplemented source addressing mode %d", mode)
	}
	return 0, fmt.Errorf("invalid size for get operand")
}

// PutOperand writes a value using the specified addressing mode.
// This is the core of resolving the "destination" part of an instruction.
func (c *CPU) PutOperand(mode, reg uint16, size Size, value uint32) error {
	ea, err := c.resolveAlterableEA(mode, reg, size)
	if err != nil {
		return err
	}
	return c.writeResolvedEA(ea, size, value)
}

// signExtend16 correctly sign-extends a 16-bit value to 32 bits.
func signExtend16(v uint16) int32 {
	return int32(int16(v))
}
