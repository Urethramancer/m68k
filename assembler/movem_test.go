package assembler

import (
	"testing"

	"github.com/Urethramancer/m68k/cpu"
)

func TestParseMovemList_Simple(t *testing.T) {
	m, err := parseMovemList("d0/d1/a0")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	// d0=bit0, d1=bit1, a0=bit8 => mask = 1|2|256 = 259
	if m != 259 {
		t.Fatalf("unexpected mask: %d", m)
	}
}

func TestParseMovemList_Range(t *testing.T) {
	m, err := parseMovemList("d0-d3")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	// bits 0..3 set => 0x000F
	if m != 0x000F {
		t.Fatalf("unexpected mask for d0-d3: 0x%04X", m)
	}
}

func TestParseMovemList_RangeSwap(t *testing.T) {
	m, err := parseMovemList("d3-d1")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if m != 0x000E { // bits 1..3
		t.Fatalf("unexpected mask for d3-d1: 0x%04X", m)
	}
}

func TestParseMovemList_CrossGroupError(t *testing.T) {
	_, err := parseMovemList("d3-a1")
	if err == nil {
		t.Fatalf("expected error for crossing groups")
	}
}

func TestAssembleMovemStore_PreDecReversal(t *testing.T) {
	asm := newAssembler()
	// MOVEM.W d0-d3, -(a7) => 0x48A7 0xF000 (bit 15=D0..bit 12=D3)
	src := Operand{Raw: "d0-d3"}
	dst := Operand{Raw: "-(a7)", Mode: cpu.ModeAddrPreDec, Register: 7}
	words, err := asm.assembleMovem(mnWithSize("movem", cpu.SizeWord), []Operand{src, dst})
	if err != nil {
		t.Fatalf("assembleMovem failed: %v", err)
	}
	if len(words) != 2 || words[0] != 0x48A7 || words[1] != 0xF000 {
		t.Fatalf("expected [48A7 F000], got %04X", words)
	}

	// Single register store to -(a7) and negative displacement load.
	code, err := Assemble("movem.l d0,-(a7)\nmovem.l -4(a6),d0-d3\nmovem.l (a0)+,d0", 0)
	if err != nil {
		t.Fatalf("Assemble movem forms failed: %v", err)
	}
	// movem.l d0,-(a7): 48E7 8000
	// movem.l -4(a6),d0-d3: 4CEE 000F FFFC
	// movem.l (a0)+,d0: 4CD8 0001
	want := []byte{0x48, 0xE7, 0x80, 0x00, 0x4C, 0xEE, 0x00, 0x0F, 0xFF, 0xFC, 0x4C, 0xD8, 0x00, 0x01}
	if len(code) != len(want) {
		t.Fatalf("got % X, want % X", code, want)
	}
	for i := range want {
		if code[i] != want[i] {
			t.Fatalf("mismatch at %d: got % X, want % X", i, code, want)
		}
	}

	// Malformed range must error, not panic.
	if _, err := parseMovemList("-d0"); err == nil {
		t.Fatalf("expected error for malformed range -d0")
	}
	if _, err := parseMovemList("d0-"); err == nil {
		t.Fatalf("expected error for malformed range d0-")
	}
}

func mnWithSize(name string, sz cpu.Size) Mnemonic {
	return Mnemonic{Value: name, Size: sz}
}
