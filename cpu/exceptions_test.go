package cpu

import "testing"

func TestResetLoadsVectors0And1(t *testing.T) {
	c := New(0x2000, 0)
	c.WriteU32(0x0000, 0x00001800) // Initial SSP
	c.WriteU32(0x0004, 0x00000400) // Initial PC
	if err := c.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if c.SSP != 0x1800 || c.A[7] != 0x1800 || c.PC != 0x400 || c.SR != (SRS|SRI) {
		t.Fatalf("Reset state: SSP=%#x A7=%#x PC=%#x SR=%#04x", c.SSP, c.A[7], c.PC, c.SR)
	}
}

func TestTrapUserToSupervisorAndRTE(t *testing.T) {
	c := New(0x2000, 0)
	c.Running = true

	// Install TRAP #0 handler at 0x0800 (vector 32 -> 0x080).
	c.WriteU32(uint32(VecTRAPBase)*4, 0x0800)
	// Handler at 0x0800: MOVEQ #42, D0 (0x702A), RTE (0x4E73)
	c.WriteU16(0x0800, 0x702A)
	c.WriteU16(0x0802, OPRTE)

	// User code at 0x0400: TRAP #0 (0x4E40), MOVEQ #7, D1 (0x7207)
	c.WriteU16(0x0400, 0x4E40)
	c.WriteU16(0x0402, 0x7207)

	// Set up SSP = 0x1800, USP = 0x1000, and switch into user mode with SR = 0x0005 (Z|C).
	c.SSP = 0x1800
	c.A[7] = 0x1800
	c.USP = 0x1000
	c.setSR(SRZ | SRC)
	c.PC = 0x0400

	// 1. Execute TRAP #0 -> enters supervisor mode, pushes frame on SSP, jumps to 0x0800.
	if err := c.Execute(); err != nil {
		t.Fatalf("TRAP #0 failed: %v", err)
	}
	if c.PC != 0x0800 {
		t.Fatalf("PC after TRAP #0 = %#x, want 0x0800", c.PC)
	}
	if (c.SR & SRS) == 0 {
		t.Fatalf("expected supervisor mode inside TRAP handler, SR=%#04x", c.SR)
	}
	if c.A[7] != 0x17FA || c.USP != 0x1000 {
		t.Fatalf("stack after TRAP #0: A7(SSP)=%#x USP=%#x, want 0x17FA / 0x1000", c.A[7], c.USP)
	}
	if gotSR := c.ReadU16(0x17FA); gotSR != (SRZ | SRC) {
		t.Fatalf("pushed SR = %#04x, want %#04x", gotSR, SRZ|SRC)
	}
	if gotPC := c.ReadU32(0x17FC); gotPC != 0x0402 {
		t.Fatalf("pushed PC = %#08x, want 0x00000402", gotPC)
	}

	// 2. Execute handler: MOVEQ #42, D0; RTE.
	if err := c.Execute(); err != nil {
		t.Fatalf("handler MOVEQ failed: %v", err)
	}
	if err := c.Execute(); err != nil {
		t.Fatalf("handler RTE failed: %v", err)
	}

	// Back in user mode at 0x0402 with USP restored and original SR restored.
	if c.PC != 0x0402 || c.SR != (SRZ|SRC) || c.A[7] != 0x1000 || c.SSP != 0x1800 {
		t.Fatalf("post-RTE state: PC=%#x SR=%#04x A7=%#x SSP=%#x", c.PC, c.SR, c.A[7], c.SSP)
	}

	// 3. Execute next user instruction: MOVEQ #7, D1.
	if err := c.Execute(); err != nil {
		t.Fatalf("post-RTE MOVEQ failed: %v", err)
	}
	if c.D[0] != 42 || c.D[1] != 7 {
		t.Fatalf("D0=%d D1=%d, want 42 and 7", c.D[0], c.D[1])
	}
}

func TestTrap15UnpopulatedHaltsCleanly(t *testing.T) {
	c := New(0x1000, 0)
	c.Running = true
	c.WriteU16(0x0400, 0x4E4F) // TRAP #15
	c.PC = 0x0400
	if err := c.Execute(); err != nil {
		t.Fatalf("TRAP #15 failed: %v", err)
	}
	if c.Running {
		t.Fatalf("expected CPU to halt on unpopulated TRAP #15")
	}
}

func TestExceptionVectors_AddressIllegalLineAFPrivilege(t *testing.T) {
	tests := []struct {
		name      string
		vec       uint8
		opcode    uint16
		userMode  bool
		setup     func(*CPU)
		checkPost func(*testing.T, *CPU)
	}{
		{
			name:   "AddressErrorRestoresSrcPostInc",
			vec:    VecAddressError,
			opcode: 0x3298, // MOVE.W (A0)+, (A1)
			setup: func(c *CPU) {
				c.A[0] = 0x0500
				c.A[1] = 0x0501 // Odd destination -> address error!
			},
			checkPost: func(t *testing.T, c *CPU) {
				if c.A[0] != 0x0500 {
					t.Fatalf("A0 mutated to %#x on address error, want 0x0500", c.A[0])
				}
			},
		},
		{
			name:   "IllegalInstruction",
			vec:    VecIllegal,
			opcode: OPILLEGAL,
		},
		{
			name:   "LineA",
			vec:    VecLineA,
			opcode: 0xA123,
		},
		{
			name:   "LineF",
			vec:    VecLineF,
			opcode: 0xF456,
		},
		{
			name:     "PrivilegeViolationOnRTE",
			vec:      VecPrivilege,
			opcode:   OPRTE,
			userMode: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := New(0x2000, 0)
			c.Running = true
			c.SSP = 0x1800
			c.A[7] = 0x1800
			c.USP = 0x1000
			c.WriteU32(uint32(tc.vec)*4, 0x0900)
			c.WriteU16(0x0400, tc.opcode)
			c.PC = 0x0400
			if tc.userMode {
				c.setSR(0x0000)
			}
			if tc.setup != nil {
				tc.setup(c)
			}
			if err := c.Execute(); err != nil {
				t.Fatalf("Execute failed: %v", err)
			}
			if c.PC != 0x0900 {
				t.Fatalf("PC = %#x, want 0x0900 (vector %d)", c.PC, tc.vec)
			}
			if gotPC := c.ReadU32(c.A[7] + 2); gotPC != 0x0400 {
				t.Fatalf("stacked PC = %#x, want 0x0400", gotPC)
			}
			if tc.checkPost != nil {
				tc.checkPost(t, c)
			}
		})
	}
}

func TestDivZeroChkTrapv(t *testing.T) {
	c := New(0x2000, 0)
	c.Running = true
	c.SSP = 0x1800
	c.A[7] = 0x1800
	c.WriteU32(uint32(VecZeroDivide)*4, 0x0900)
	c.WriteU32(uint32(VecCHK)*4, 0x0910)
	c.WriteU32(uint32(VecTRAPV)*4, 0x0920)

	// 1. DIVU #0, D0 -> 0x80FC 0x0000 -> Vector 5 (0x0900)
	c.D[0] = 100
	c.WriteU16(0x0400, 0x80FC)
	c.WriteU16(0x0402, 0x0000)
	c.PC = 0x0400
	if err := c.Execute(); err != nil {
		t.Fatalf("DIVU #0 failed: %v", err)
	}
	if c.PC != 0x0900 {
		t.Fatalf("DIVU #0 PC = %#x, want 0x0900", c.PC)
	}

	// 2. Normal DIVU #7, D0 (100 / 7 = 14 rem 2)
	c.WriteU16(0x0410, 0x80FC)
	c.WriteU16(0x0412, 0x0007)
	c.PC = 0x0410
	if err := c.Execute(); err != nil {
		t.Fatalf("DIVU #7 failed: %v", err)
	}
	if c.D[0] != 0x0002000E {
		t.Fatalf("DIVU result = %#08x, want 0x0002000E", c.D[0])
	}

	// 3. CHK #10, D1 with D1 = -1 -> sets N, traps to vector 6 (0x0910)
	// CHK.W #<data>, D1 -> 0x43BC <data>
	c.D[1] = 0xFFFF
	c.SR = SRS
	c.WriteU16(0x0420, 0x43BC)
	c.WriteU16(0x0422, 10)
	c.PC = 0x0420
	if err := c.Execute(); err != nil {
		t.Fatalf("CHK failed: %v", err)
	}
	if c.PC != 0x0910 || (c.SR&SRN) == 0 {
		t.Fatalf("CHK(-1): PC=%#x SR=%#04x, want PC=0x0910 and N=1", c.PC, c.SR)
	}

	// 4. TRAPV with V=0 does not trap; with V=1 traps to vector 7 (0x0920)
	c.WriteU16(0x0430, OPTRAPV)
	c.SR = SRS
	c.PC = 0x0430
	if err := c.Execute(); err != nil {
		t.Fatalf("TRAPV(V=0) failed: %v", err)
	}
	if c.PC != 0x0432 {
		t.Fatalf("TRAPV(V=0) PC=%#x, want 0x0432", c.PC)
	}
	c.SR = SRS | SRV
	c.PC = 0x0430
	if err := c.Execute(); err != nil {
		t.Fatalf("TRAPV(V=1) failed: %v", err)
	}
	if c.PC != 0x0920 {
		t.Fatalf("TRAPV(V=1) PC=%#x, want 0x0920", c.PC)
	}
}
