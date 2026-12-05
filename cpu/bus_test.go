package cpu

import "testing"

func TestAddressBus24BitMasking(t *testing.T) {
	c := New(0x2000, 0)
	c.Running = true
	c.WriteU16(0x0100, 0xCAFE)

	// (A0) with non-zero top byte in A0.
	c.A[0] = 0xAA000100
	// MOVE.W (A0), D0 -> 0x3010
	c.WriteU16(0x0000, 0x3010)
	c.PC = 0x0000
	if err := c.Execute(); err != nil {
		t.Fatalf("MOVE.W (A0),D0 with 24-bit masked A0 failed: %v", err)
	}
	if got := c.D[0] & 0xFFFF; got != 0xCAFE {
		t.Fatalf("D0 = 0x%04X, want 0xCAFE", got)
	}

	// (xxx).L with non-zero top byte.
	// MOVE.W $BB000100.L, D1 -> 0x3239 0xBB00 0x0100
	c.WriteU16(0x0002, 0x3239)
	c.WriteU32(0x0004, 0xBB000100)
	if err := c.Execute(); err != nil {
		t.Fatalf("MOVE.W $BB000100,D1 failed: %v", err)
	}
	if got := c.D[1] & 0xFFFF; got != 0xCAFE {
		t.Fatalf("D1 = 0x%04X, want 0xCAFE", got)
	}
}

func TestAddressBus16MBHighMemoryAndStackWrap(t *testing.T) {
	c := New(16*1024*1024, 0)
	c.Running = true

	// MOVEA.W #$8000, A0 sets A0 = 0xFFFF8000; on a 24-bit bus this addresses 0x00FF8000.
	c.WriteU16(0x00FF8000, 0xBEEF)
	// MOVEA.W #$8000, A0 -> 0x307C 0x8000
	c.WriteU16(0x0000, 0x307C)
	c.WriteU16(0x0002, 0x8000)
	// MOVE.W (A0), D0 -> 0x3010
	c.WriteU16(0x0004, 0x3010)
	// MOVE.L D0, -(A7) -> 0x2F00
	c.WriteU16(0x0006, 0x2F00)

	c.PC = 0
	c.A[7] = 0 // Wraps via -(A7) to 0xFFFFFFFC -> 0x00FFFFFC on 24-bit bus.
	c.D[0] = 0x12340000

	for i := 0; i < 3; i++ {
		if err := c.Execute(); err != nil {
			t.Fatalf("step %d failed: %v", i, err)
		}
	}
	if c.A[0] != 0xFFFF8000 {
		t.Fatalf("A0 = 0x%08X, want 0xFFFF8000", c.A[0])
	}
	if c.D[0] != 0x1234BEEF {
		t.Fatalf("D0 = 0x%08X, want 0x1234BEEF", c.D[0])
	}
	if c.A[7] != 0xFFFFFFFC {
		t.Fatalf("A7 = 0x%08X, want 0xFFFFFFFC", c.A[7])
	}
	if got := c.ReadU32(0x00FFFFFC); got != 0x1234BEEF {
		t.Fatalf("stack top [0x00FFFFFC] = 0x%08X, want 0x1234BEEF", got)
	}
}
