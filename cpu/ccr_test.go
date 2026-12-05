package cpu

import "testing"

func TestStatusRegisterAndUSP(t *testing.T) {
	c := New(0x1000, 0)
	c.Running = true
	c.A[7] = 0x0800 // SSP while in supervisor mode
	c.A[0] = 0x0400

	// MOVE A0, USP (0x4E60)
	c.WriteU16(0x0000, 0x4E60)
	// MOVE USP, A1 (0x4E69)
	c.WriteU16(0x0002, 0x4E69)
	// MOVE #$001F, CCR (0x44FC 0x001F)
	c.WriteU16(0x0004, 0x44FC)
	c.WriteU16(0x0006, 0x001F)
	// ANDI #$0015, CCR (0x023C 0x0015)
	c.WriteU16(0x0008, 0x023C)
	c.WriteU16(0x000A, 0x0015)
	// EORI #$0005, CCR (0x0A3C 0x0005) -> 0x10 (X only)
	c.WriteU16(0x000C, 0x0A3C)
	c.WriteU16(0x000E, 0x0005)
	// ORI #$0002, CCR (0x003C 0x0002) -> 0x12 (X|V)
	c.WriteU16(0x0010, 0x003C)
	c.WriteU16(0x0012, 0x0002)
	// MOVE SR, D0 (0x40C0)
	c.WriteU16(0x0014, 0x40C0)
	// MOVE #$0000, SR (0x46FC 0x0000) -> drop to user mode, swaps A7 with USP!
	c.WriteU16(0x0016, 0x46FC)
	c.WriteU16(0x0018, 0x0000)

	c.PC = 0
	for i := 0; i < 8; i++ {
		if err := c.Execute(); err != nil {
			t.Fatalf("step %d failed: %v", i, err)
		}
	}

	if c.USP != 0x0400 || c.A[1] != 0x0400 {
		t.Fatalf("USP=0x%X A1=0x%X, want 0x400", c.USP, c.A[1])
	}
	if got := c.D[0] & 0xFFFF; got != (SRS | SRI | SRX | SRV) {
		t.Fatalf("MOVE SR,D0 = 0x%04X, want 0x%04X", got, SRS|SRI|SRX|SRV)
	}
	if (c.SR & SRS) != 0 {
		t.Fatalf("expected user mode after MOVE #$0000,SR, got SR=0x%04X", c.SR)
	}
	if c.A[7] != 0x0400 || c.SSP != 0x0800 {
		t.Fatalf("after user switch: A7=0x%X SSP=0x%X, want A7=0x400 SSP=0x800", c.A[7], c.SSP)
	}

	// Privileged MOVE #$2700,SR in user mode must fail.
	c.WriteU16(0x001A, 0x46FC)
	c.WriteU16(0x001C, 0x2700)
	if err := c.Execute(); err == nil {
		t.Fatalf("expected privilege violation in user mode")
	}
}

func TestAddxSubxFlags(t *testing.T) {
	c := New(0x1000, 0)
	c.Running = true

	// ADDX.B D0, D1 (0xD300): 0xFF + 0x00 + X=1 => 0x00, C=1, X=1, Z unchanged (stays 1).
	c.D[0] = 0x00
	c.D[1] = 0xFF
	c.SR = SRS | SRX | SRZ
	c.WriteU16(0x0000, 0xD300)
	c.PC = 0
	if err := c.Execute(); err != nil {
		t.Fatalf("ADDX failed: %v", err)
	}
	if c.D[1]&0xFF != 0x00 {
		t.Fatalf("ADDX result = 0x%02X, want 0x00", c.D[1]&0xFF)
	}
	if got := c.SR & ccrMask; got != (SRX | SRZ | SRC) {
		t.Fatalf("ADDX CCR = 0x%02X, want 0x%02X (X|Z|C)", got, SRX|SRZ|SRC)
	}

	// ADDX.B with Z initially 0 and zero result must keep Z=0.
	c.D[0] = 0x00
	c.D[1] = 0x00
	c.SR = SRS
	c.PC = 0
	if err := c.Execute(); err != nil {
		t.Fatalf("ADDX(2) failed: %v", err)
	}
	if (c.SR & SRZ) != 0 {
		t.Fatalf("ADDX must not set Z when Z was 0, SR=0x%04X", c.SR)
	}

	// SUBX.B D0, D1 (0x9300): 0x80 - 0x00 - X=1 => 0x7F, V=1, C=0, X=0, Z cleared.
	c.D[0] = 0x00
	c.D[1] = 0x80
	c.SR = SRS | SRX | SRZ
	c.WriteU16(0x0002, 0x9300)
	c.PC = 2
	if err := c.Execute(); err != nil {
		t.Fatalf("SUBX failed: %v", err)
	}
	if c.D[1]&0xFF != 0x7F {
		t.Fatalf("SUBX result = 0x%02X, want 0x7F", c.D[1]&0xFF)
	}
	if got := c.SR & ccrMask; got != SRV {
		t.Fatalf("SUBX CCR = 0x%02X, want 0x%02X (V only)", got, SRV)
	}
}

func TestBCDInstructions(t *testing.T) {
	c := New(0x1000, 0)
	c.Running = true

	// ABCD D0, D1 (0xC300): 0x99 + 0x01 + X=0 => 0x00, C=1, X=1, Z stays 1.
	c.D[0] = 0x01
	c.D[1] = 0x99
	c.SR = SRS | SRZ
	c.WriteU16(0x0000, 0xC300)
	c.PC = 0
	if err := c.Execute(); err != nil {
		t.Fatalf("ABCD failed: %v", err)
	}
	if c.D[1]&0xFF != 0x00 {
		t.Fatalf("ABCD result = 0x%02X, want 0x00", c.D[1]&0xFF)
	}
	if got := c.SR & (SRX | SRZ | SRC); got != (SRX | SRZ | SRC) {
		t.Fatalf("ABCD flags = 0x%02X, want X|Z|C", got)
	}

	// SBCD D0, D1 (0x8300): 0x10 - 0x01 - X=0 => 0x09, C=0, X=0, Z cleared.
	c.D[0] = 0x01
	c.D[1] = 0x10
	c.SR = SRS | SRZ
	c.WriteU16(0x0002, 0x8300)
	c.PC = 2
	if err := c.Execute(); err != nil {
		t.Fatalf("SBCD failed: %v", err)
	}
	if c.D[1]&0xFF != 0x09 {
		t.Fatalf("SBCD result = 0x%02X, want 0x09", c.D[1]&0xFF)
	}
	if (c.SR & (SRX | SRZ | SRC)) != 0 {
		t.Fatalf("SBCD flags = 0x%02X, want 0", c.SR&(SRX|SRZ|SRC))
	}

	// NBCD D1 (0x4801): 0x00 - 0x01 - X=0 => 0x99, C=1, X=1.
	c.D[1] = 0x01
	c.SR = SRS | SRZ
	c.WriteU16(0x0004, 0x4801)
	c.PC = 4
	if err := c.Execute(); err != nil {
		t.Fatalf("NBCD failed: %v", err)
	}
	if c.D[1]&0xFF != 0x99 {
		t.Fatalf("NBCD result = 0x%02X, want 0x99", c.D[1]&0xFF)
	}
	if got := c.SR & (SRX | SRZ | SRC); got != (SRX | SRC) {
		t.Fatalf("NBCD flags = 0x%02X, want X|C", got)
	}
}

func TestShiftRotateCCR(t *testing.T) {
	c := New(0x1000, 0)
	c.Running = true

	// 1. ROXL.B D1, D0 with D1=0 and X=1 -> C must equal X (1), X unchanged!
	// ROXL.B D1, D0: 1110 001 1 00 1 10 000 = 0xE330
	c.D[0] = 0x05
	c.D[1] = 0
	c.SR = SRS | SRX
	c.WriteU16(0x0000, 0xE330)
	c.PC = 0
	if err := c.Execute(); err != nil {
		t.Fatalf("ROXL count=0 failed: %v", err)
	}
	if got := c.SR & ccrMask; got != (SRX | SRC) {
		t.Fatalf("ROXL count=0 CCR = 0x%02X, want X|C (0x11)", got)
	}

	// 2. LSL.B D1, D0 with D1=0 and X=1 -> C cleared (0), X unchanged (1).
	// LSL.B D1, D0: 1110 001 1 00 1 01 000 = 0xE328
	c.D[0] = 0x05
	c.D[1] = 0
	c.SR = SRS | SRX | SRC
	c.WriteU16(0x0002, 0xE328)
	c.PC = 2
	if err := c.Execute(); err != nil {
		t.Fatalf("LSL count=0 failed: %v", err)
	}
	if got := c.SR & ccrMask; got != SRX {
		t.Fatalf("LSL count=0 CCR = 0x%02X, want X only (0x10)", got)
	}

	// 3. ASL.B #2, D0 on 0x40: bit 7 changes 0->1->0, so V=1, C=1, X=1, Z=1!
	// ASL.B #2, D0: 1110 010 1 00 0 00 000 = 0xE500
	c.D[0] = 0x40
	c.SR = SRS
	c.WriteU16(0x0004, 0xE500)
	c.PC = 4
	if err := c.Execute(); err != nil {
		t.Fatalf("ASL.B #2 failed: %v", err)
	}
	if c.D[0]&0xFF != 0x00 {
		t.Fatalf("ASL.B #2 result = 0x%02X, want 0x00", c.D[0]&0xFF)
	}
	if got := c.SR & ccrMask; got != (SRX | SRZ | SRV | SRC) {
		t.Fatalf("ASL.B #2 CCR = 0x%02X, want X|Z|V|C (0x17)", got)
	}

	// 4. ROL.B #1, D0 on 0x81 with X=0: result 0x03, C=1, X unchanged (0), V=0.
	// ROL.B #1, D0: 1110 001 1 00 0 11 000 = 0xE318
	c.D[0] = 0x81
	c.SR = SRS
	c.WriteU16(0x0006, 0xE318)
	c.PC = 6
	if err := c.Execute(); err != nil {
		t.Fatalf("ROL.B #1 failed: %v", err)
	}
	if c.D[0]&0xFF != 0x03 {
		t.Fatalf("ROL.B #1 result = 0x%02X, want 0x03", c.D[0]&0xFF)
	}
	if got := c.SR & ccrMask; got != SRC {
		t.Fatalf("ROL.B #1 CCR = 0x%02X, want C only (0x01)", got)
	}

	// 5. ROXR.B #1, D0 on 0x01 with X=1: result 0x80, N=1, C=1, X=1.
	// ROXR.B #1, D0: 1110 001 0 00 0 10 000 = 0xE210
	c.D[0] = 0x01
	c.SR = SRS | SRX
	c.WriteU16(0x0008, 0xE210)
	c.PC = 8
	if err := c.Execute(); err != nil {
		t.Fatalf("ROXR.B #1 failed: %v", err)
	}
	if c.D[0]&0xFF != 0x80 {
		t.Fatalf("ROXR.B #1 result = 0x%02X, want 0x80", c.D[0]&0xFF)
	}
	if got := c.SR & ccrMask; got != (SRX | SRN | SRC) {
		t.Fatalf("ROXR.B #1 CCR = 0x%02X, want X|N|C (0x19)", got)
	}
}
