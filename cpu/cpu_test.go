package cpu

import "testing"

func TestStepSize_A7Alignment(t *testing.T) {
	c := New(1024, 0)
	c.A[0] = 0x100
	c.A[7] = 0x200
	c.Mem[0x100] = 0x42
	c.Mem[0x200] = 0x99

	// Byte post-increment on A0 steps by 1.
	v, err := c.GetOperand(ModeAddrPostInc, 0, SizeByte)
	if err != nil || v != 0x42 || c.A[0] != 0x101 {
		t.Fatalf("A0 byte postinc: val=%#x A0=%#x err=%v", v, c.A[0], err)
	}
	// Byte post-increment on A7 steps by 2.
	v, err = c.GetOperand(ModeAddrPostInc, 7, SizeByte)
	if err != nil || v != 0x99 || c.A[7] != 0x202 {
		t.Fatalf("A7 byte postinc: val=%#x A7=%#x err=%v", v, c.A[7], err)
	}
	// Byte pre-decrement on A0 steps by 1; on A7 steps by 2.
	if err := c.PutOperand(ModeAddrPreDec, 0, SizeByte, 0x55); err != nil || c.A[0] != 0x100 || c.Mem[0x100] != 0x55 {
		t.Fatalf("A0 byte predec: A0=%#x mem=%#x err=%v", c.A[0], c.Mem[0x100], err)
	}
	if err := c.PutOperand(ModeAddrPreDec, 7, SizeByte, 0xAA); err != nil || c.A[7] != 0x200 || c.Mem[0x200] != 0xAA {
		t.Fatalf("A7 byte predec: A7=%#x mem=%#x err=%v", c.A[7], c.Mem[0x200], err)
	}
}

func TestMove_AdvancesDestinationPC(t *testing.T) {
	c := New(1024, 0)
	c.Running = true
	c.A[0] = 0x100
	// MOVE.W #$1234, 4(A0) => 0x317C 0x1234 0x0004
	// Followed by MOVEQ #7, D0 => 0x7007
	code := []byte{0x31, 0x7C, 0x12, 0x34, 0x00, 0x04, 0x70, 0x07}
	copy(c.Mem, code)

	if err := c.Execute(); err != nil {
		t.Fatalf("MOVE.W failed: %v", err)
	}
	if c.PC != 6 {
		t.Fatalf("PC after MOVE.W = %d, want 6", c.PC)
	}
	if got := c.ReadU16(0x104); got != 0x1234 {
		t.Fatalf("mem[0x104] = %#04x, want 0x1234", got)
	}
	if err := c.Execute(); err != nil {
		t.Fatalf("MOVEQ failed: %v", err)
	}
	if c.D[0] != 7 {
		t.Fatalf("D0 = %d, want 7", c.D[0])
	}
}

func TestAdd_DirectionAndSingleEA(t *testing.T) {
	c := New(1024, 0)
	c.Running = true
	c.D[0] = 5
	c.A[0] = 0x100
	c.WriteU16(0x100, 10)
	// ADD.W D0, (A0)+ => 0xD158
	copy(c.Mem, []byte{0xD1, 0x58})

	if err := c.Execute(); err != nil {
		t.Fatalf("ADD.W D0,(A0)+ failed: %v", err)
	}
	if got := c.ReadU16(0x100); got != 15 {
		t.Fatalf("mem[0x100] = %d, want 15", got)
	}
	if c.A[0] != 0x102 {
		t.Fatalf("A0 = %#x, want 0x102 (must increment once)", c.A[0])
	}
	if c.D[0] != 5 {
		t.Fatalf("D0 mutated to %d, want 5", c.D[0])
	}
}

func TestAddq_AddressRegisterPreservesUpperBitsAndCCR(t *testing.T) {
	c := New(1024, 0)
	c.Running = true
	c.A[1] = 0x0001FFFF
	c.SR = SRZ | SRN
	// ADDQ.W #1, A1 => 0x5249
	copy(c.Mem, []byte{0x52, 0x49})

	if err := c.Execute(); err != nil {
		t.Fatalf("ADDQ.W #1,A1 failed: %v", err)
	}
	if c.A[1] != 0x00020000 {
		t.Fatalf("A1 = %#08x, want 0x00020000", c.A[1])
	}
	if c.SR != (SRZ | SRN) {
		t.Fatalf("SR changed to %#04x, want %#04x", c.SR, SRZ|SRN)
	}
}

func TestRTS_NotSwallowedByTRAP(t *testing.T) {
	c := New(1024, 0)
	c.Running = true
	c.A[7] = 0x200
	c.WriteU32(0x200, 0x00000080)
	// RTS => 0x4E75
	copy(c.Mem, []byte{0x4E, 0x75})

	if err := c.Execute(); err != nil {
		t.Fatalf("RTS failed: %v", err)
	}
	if c.PC != 0x80 || c.A[7] != 0x204 {
		t.Fatalf("RTS: PC=%#x A7=%#x, want PC=0x80 A7=0x204", c.PC, c.A[7])
	}
}

func TestBoundsChecking_NoPanic(t *testing.T) {
	c := New(64, 0)
	c.Running = true
	c.PC = 64 // OOB fetch
	if err := c.Execute(); err == nil {
		t.Fatalf("expected OOB fetch error")
	}

	c.PC = 0
	c.A[7] = 64 // OOB stack for RTS
	copy(c.Mem, []byte{0x4E, 0x75})
	if err := c.Execute(); err == nil {
		t.Fatalf("expected OOB RTS stack error")
	}
}

func TestBytesToWords_DoesNotMutateCaller(t *testing.T) {
	buf := make([]byte, 3, 4)
	buf[0], buf[1], buf[2] = 0x12, 0x34, 0x56
	buf[:4][3] = 0xFF
	words := BytesToWords(buf)
	if len(words) != 2 || words[0] != 0x1234 || words[1] != 0x5600 {
		t.Fatalf("unexpected words: %04X", words)
	}
	if buf[:4][3] != 0xFF {
		t.Fatalf("BytesToWords mutated caller's backing array")
	}
}

func TestNitpickFixes(t *testing.T) {
	// Reset SR is supervisor + IPL 7 (0x2700), negative sizes don't panic.
	cNeg := New(-1, -1)
	if cNeg.SR != (SRS|SRI) || len(cNeg.Mem) != 0 {
		t.Fatalf("unexpected reset CPU state: SR=%04X len=%d", cNeg.SR, len(cNeg.Mem))
	}

	// Out-of-bounds ReadU16/WriteU16 must not panic.
	if v := cNeg.ReadU16(0); v != 0 {
		t.Fatalf("expected 0 from OOB ReadU16, got %04X", v)
	}
	cNeg.WriteU16(0, 0x1234)

	// Absolute short $8000.W masks to 24-bit 0x00FF8000 in 16 MB RAM.
	c16 := New(16*1024*1024, 0)
	c16.Running = true
	// MOVE.W #$1234, $8000.W -> 31FC 1234 8000
	copy(c16.Mem, []byte{0x31, 0xFC, 0x12, 0x34, 0x80, 0x00})
	if err := c16.Execute(); err != nil {
		t.Fatalf("MOVE.W #$1234,$8000.W failed: %v", err)
	}
	if got := c16.ReadU16(0x00FF8000); got != 0x1234 {
		t.Fatalf("expected 0x1234 at 0x00FF8000, got 0x%04X", got)
	}

	// PC-relative MOVE.W (2,PC), D0 -> 303A 0002 followed by word 0xBEEF at PC+2+2=4.
	c := New(64, 0)
	c.Running = true
	copy(c.Mem, []byte{0x30, 0x3A, 0x00, 0x02, 0xBE, 0xEF})
	if err := c.Execute(); err != nil {
		t.Fatalf("MOVE.W (2,PC),D0 failed: %v", err)
	}
	if c.D[0] != 0xBEEF {
		t.Fatalf("expected D0=0xBEEF, got 0x%08X", c.D[0])
	}

	// Unaligned word write must return an address error.
	c.PC = 0
	copy(c.Mem, []byte{0x31, 0xFC, 0x12, 0x34, 0x00, 0x21}) // MOVE.W #$1234,$0021.W
	if err := c.Execute(); err == nil {
		t.Fatalf("expected address error on odd word write")
	}

	// Decode failure must restore PC to the faulting opcode.
	c.PC = 16
	copy(c.Mem[16:], []byte{0x4A, 0xFC}) // ILLEGAL (unimplemented)
	if err := c.Execute(); err == nil {
		t.Fatalf("expected decode error")
	}
	if c.PC != 16 {
		t.Fatalf("expected PC=16 after decode failure, got %d", c.PC)
	}
}
