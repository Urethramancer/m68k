package vm

import (
	"testing"
)

func TestLoadCode_BoundsCheck(t *testing.T) {
	v := New(64, 0)
	if err := v.LoadCode(60, []byte{1, 2, 3, 4, 5}); err == nil {
		t.Fatalf("expected bounds error when loading past memory end")
	}
	if err := v.LoadCode(0xFFFFFFF0, []byte{1, 2, 3, 4}); err == nil {
		t.Fatalf("expected bounds error on uint32 wraparound")
	}
	if err := v.LoadCode(16, []byte{0x4E, 0x4F}); err != nil {
		t.Fatalf("valid LoadCode failed: %v", err)
	}
	if v.CPU.PC != 16 {
		t.Fatalf("PC = %d, want 16", v.CPU.PC)
	}
}

func TestDumpMemory_MultiLineAndOverflow(t *testing.T) {
	v := New(64, 0)
	// Must not panic on >16 bytes or uint32 overflow.
	v.DumpMemory(0, 64)
	v.DumpMemory(0xFFFFFFF0, 0x20)
}

func TestVMLifecycle_NoDeadlockOrRace(t *testing.T) {
	v := New(1024, 0)
	// Stop before Start must not deadlock.
	v.Stop()

	// Load TRAP #15 (0x4E4F) which halts the CPU.
	if err := v.LoadCode(0, []byte{0x4E, 0x4F}); err != nil {
		t.Fatalf("LoadCode failed: %v", err)
	}
	v.Start()
	<-v.Quit
	v.Stop()

	if err := v.LastError(); err != nil {
		t.Fatalf("unexpected VM error: %v", err)
	}
}
