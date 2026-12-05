package cpu

import (
	"encoding/binary"
	"fmt"
)

// AddressMask masks 32-bit effective addresses to the MC68000's 24-bit address bus (16 MB).
const AddressMask uint32 = 0x00FFFFFF

func (c *CPU) checkBounds(addr uint32, size uint64) error {
	addr &= AddressMask
	if uint64(addr)+size > uint64(len(c.Mem)) {
		return fmt.Errorf("memory access out of bounds at 0x%08X (size %d, mem %d)", addr, size, len(c.Mem))
	}
	return nil
}

func (c *CPU) checkAccess(addr uint32, size Size) error {
	n := uint64(size.Bytes())
	if n == 0 {
		return fmt.Errorf("invalid access size %d", size)
	}
	if n > 1 && addr&1 != 0 {
		return fmt.Errorf("%w: unaligned %d-byte access at 0x%08X", errAddressError, n, addr&AddressMask)
	}
	return c.checkBounds(addr, n)
}

func (c *CPU) readMemByte(addr uint32) (byte, error) {
	addr &= AddressMask
	if err := c.checkBounds(addr, 1); err != nil {
		return 0, err
	}
	return c.Mem[addr], nil
}

func (c *CPU) writeMemByte(addr uint32, val byte) error {
	addr &= AddressMask
	if err := c.checkBounds(addr, 1); err != nil {
		return err
	}
	c.Mem[addr] = val
	return nil
}

func (c *CPU) readMemU16(addr uint32) (uint16, error) {
	addr &= AddressMask
	if addr&1 != 0 {
		return 0, fmt.Errorf("%w: unaligned word read at 0x%08X", errAddressError, addr)
	}
	if err := c.checkBounds(addr, 2); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint16(c.Mem[addr:]), nil
}

func (c *CPU) writeMemU16(addr uint32, val uint16) error {
	addr &= AddressMask
	if addr&1 != 0 {
		return fmt.Errorf("%w: unaligned word write at 0x%08X", errAddressError, addr)
	}
	if err := c.checkBounds(addr, 2); err != nil {
		return err
	}
	binary.BigEndian.PutUint16(c.Mem[addr:], val)
	return nil
}

func (c *CPU) readMemU32(addr uint32) (uint32, error) {
	addr &= AddressMask
	if addr&1 != 0 {
		return 0, fmt.Errorf("%w: unaligned long read at 0x%08X", errAddressError, addr)
	}
	if err := c.checkBounds(addr, 4); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(c.Mem[addr:]), nil
}

func (c *CPU) writeMemU32(addr uint32, val uint32) error {
	addr &= AddressMask
	if addr&1 != 0 {
		return fmt.Errorf("%w: unaligned long write at 0x%08X", errAddressError, addr)
	}
	if err := c.checkBounds(addr, 4); err != nil {
		return err
	}
	binary.BigEndian.PutUint32(c.Mem[addr:], val)
	return nil
}

// ReadU16 reads a big-endian 16-bit word from memory at the given 24-bit bus address.
// Returns 0 if the access is out of bounds.
func (c *CPU) ReadU16(addr uint32) uint16 {
	addr &= AddressMask
	if c.checkBounds(addr, 2) != nil {
		return 0
	}
	return binary.BigEndian.Uint16(c.Mem[addr:])
}

// WriteU16 writes a 16-bit word to memory at the given 24-bit bus address in big-endian format.
// No-op if the access is out of bounds.
func (c *CPU) WriteU16(addr uint32, val uint16) {
	addr &= AddressMask
	if c.checkBounds(addr, 2) != nil {
		return
	}
	binary.BigEndian.PutUint16(c.Mem[addr:], val)
}

// ReadU32 reads a big-endian 32-bit long word from memory at the given 24-bit bus address.
// Returns 0 if the access is out of bounds.
func (c *CPU) ReadU32(addr uint32) uint32 {
	addr &= AddressMask
	if c.checkBounds(addr, 4) != nil {
		return 0
	}
	return binary.BigEndian.Uint32(c.Mem[addr:])
}

// WriteU32 writes a 32-bit long word to memory at the given 24-bit bus address in big-endian format.
// No-op if the access is out of bounds.
func (c *CPU) WriteU32(addr uint32, val uint32) {
	addr &= AddressMask
	if c.checkBounds(addr, 4) != nil {
		return
	}
	binary.BigEndian.PutUint32(c.Mem[addr:], val)
}

// setNZ updates the N and Z flags in the SR based on a value and operation size.
func (c *CPU) setNZ(value uint32, size Size) {
	// Clear N and Z flags
	c.SR &^= (SRN | SRZ)

	var isZero bool
	var isNegative bool

	switch size {
	case SizeByte:
		val := int8(value)
		isZero = (val == 0)
		isNegative = (val < 0)
	case SizeWord:
		val := int16(value)
		isZero = (val == 0)
		isNegative = (val < 0)
	case SizeLong:
		val := int32(value)
		isZero = (val == 0)
		isNegative = (val < 0)
	}

	if isZero {
		c.SR |= SRZ
	}
	if isNegative {
		c.SR |= SRN
	}
}

// setFlagsArith sets the C, V, N, Z, and X flags based on an arithmetic operation.
// This is one of the most complex parts of CPU emulation.
func (c *CPU) setFlagsArith(src, dst, result uint32, size Size) {
	// Clear the flags first
	c.SR &^= (SRX | SRN | SRZ | SRV | SRC)

	var msbMask uint32
	var signMask uint32

	switch size {
	case SizeByte:
		msbMask = 0x80
		signMask = 0xFF
	case SizeWord:
		msbMask = 0x8000
		signMask = 0xFFFF
	case SizeLong:
		msbMask = 0x80000000
		signMask = 0xFFFFFFFF
	}

	// Sign bits of operands and result
	s := src & msbMask
	d := dst & msbMask
	r := result & msbMask

	// Zero flag (Z): Set if the result is zero.
	if (result & signMask) == 0 {
		c.SR |= SRZ
	}

	// Negative flag (N): Set if the most significant bit of the result is set.
	if r != 0 {
		c.SR |= SRN
	}

	// Carry flag (C): Set if a carry was generated from the most significant bit.
	// This happens if (src AND dst) OR (NOT result AND src) OR (NOT result AND dst) has its MSB set.
	if (s&d)|(^r&s)|(^r&d) != 0 {
		c.SR |= SRC
		c.SR |= SRX // Extend flag is always set with Carry
	}

	// Overflow flag (V): Set if the sign of the result is incorrect.
	// This happens if the source and destination signs are the same, but the result sign is different.
	if (s == d) && (s != r) {
		c.SR |= SRV
	}
}

func sizeMasks(size Size) (mask uint32, msb uint32) {
	switch size {
	case SizeByte:
		return 0xFF, 0x80
	case SizeWord:
		return 0xFFFF, 0x8000
	default:
		return 0xFFFFFFFF, 0x80000000
	}
}

// setFlagsSub sets X, N, Z, V, and C for subtraction (dst - src).
func (c *CPU) setFlagsSub(src, dst, result uint32, size Size) {
	c.SR &^= (SRX | SRN | SRZ | SRV | SRC)
	mask, msb := sizeMasks(size)

	a := dst & mask
	b := src & mask
	r := result & mask

	if r == 0 {
		c.SR |= SRZ
	}
	if (r & msb) != 0 {
		c.SR |= SRN
	}
	if a < b {
		c.SR |= SRC | SRX
	}
	if ((a ^ b) & (a ^ r) & msb) != 0 {
		c.SR |= SRV
	}
}

// setFlagsAddX sets X, N, Z, V, and C for extended addition (dst + src + X).
// Per MC68000 spec, Z is cleared if non-zero and unchanged if zero.
func (c *CPU) setFlagsAddX(src, dst, x uint32, size Size) uint32 {
	mask, msb := sizeMasks(size)
	a := uint64(dst & mask)
	b := uint64(src & mask)
	sum := a + b + uint64(x)
	r := sum & uint64(mask)

	c.SR &^= (SRX | SRN | SRV | SRC)
	if r != 0 {
		c.SR &^= SRZ
	}
	if (r & uint64(msb)) != 0 {
		c.SR |= SRN
	}
	if sum > uint64(mask) {
		c.SR |= SRC | SRX
	}
	if ((^(a ^ b) & (a ^ r)) & uint64(msb)) != 0 {
		c.SR |= SRV
	}
	return uint32(r)
}

// setFlagsSubX sets X, N, Z, V, and C for extended subtraction (dst - src - X).
// Per MC68000 spec, Z is cleared if non-zero and unchanged if zero.
func (c *CPU) setFlagsSubX(src, dst, x uint32, size Size) uint32 {
	mask, msb := sizeMasks(size)
	a := uint64(dst & mask)
	b := uint64(src & mask)
	sub := b + uint64(x)
	r := (a - sub) & uint64(mask)

	c.SR &^= (SRX | SRN | SRV | SRC)
	if r != 0 {
		c.SR &^= SRZ
	}
	if (r & uint64(msb)) != 0 {
		c.SR |= SRN
	}
	if a < sub {
		c.SR |= SRC | SRX
	}
	if (((a ^ b) & (a ^ r)) & uint64(msb)) != 0 {
		c.SR |= SRV
	}
	return uint32(r)
}
