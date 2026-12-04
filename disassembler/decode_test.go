package disassembler

import (
	"encoding/binary"
	"strings"
	"testing"
)

// Test MOVEP decode: opword 0x0108 pattern handled earlier; build op and one extension
func TestDecodeMovep(t *testing.T) {
	// Construct MOVEP with data reg D2 (reg=2) and addr reg A3 (mode bits)
	op := uint16(0x0108) | (2 << 9) | 3
	code := make([]byte, 2+2)
	binary.BigEndian.PutUint16(code[0:], op)
	// displacement 0x0010
	binary.BigEndian.PutUint16(code[2:], 0x0010)
	mn, ops, used := decode(op, 0, code[2:])
	if mn != "movep" && mn != "movep.w" {
		t.Fatalf("expected movep mnemonic, got %s", mn)
	}
	if used != 2 {
		t.Fatalf("expected used=2 for movep ext, got %d", used)
	}
	if ops == "" {
		t.Fatalf("expected operands text, got empty")
	}
}

func TestDecodePCRelIndex(t *testing.T) {
	// Build extension word for PC-relative with index D1.w and displacement -4
	// mode=7 reg=3 for PC index -> ea = (7<<3)|3 = 0x3B
	ext := uint16(1<<12) | uint16(0xFC) // disp -4 as uint8 = 0xFC
	code := make([]byte, 2)
	binary.BigEndian.PutUint16(code[0:], ext)
	s, used := DecodeEA(0x3B, 0, code, 1)
	if used != 2 {
		t.Fatalf("expected used=2 for pc-rel index, got %d", used)
	}
	if s == "" {
		t.Fatalf("expected non-empty operand string for pc-rel index")
	}
}

func TestReadImmediateFormatting(t *testing.T) {
	// Byte immediate, value -2
	code := []byte{0xFF, 0xFE}
	s, used := readImmediateBySize(code, 0, 0)
	if used != 2 {
		t.Fatalf("expected used=2 for byte immediate, got %d", used)
	}
	if s != "#-2" {
		t.Fatalf("unexpected immediate text: %s", s)
	}

	// Word immediate, small positive should be decimal
	code = []byte{0x00, 0x7F}
	s, used = readImmediateBySize(code, 0, 1)
	if used != 2 {
		t.Fatalf("expected used=2 for word immediate, got %d", used)
	}
	if s != "#127" {
		t.Fatalf("unexpected word immediate text: %s", s)
	}

	// Word immediate large should be hex
	code = []byte{0x12, 0x34}
	s, used = readImmediateBySize(code, 0, 1)
	if used != 2 {
		t.Fatalf("expected used=2 for word immediate, got %d", used)
	}
	if s != "#$1234" {
		t.Fatalf("expected hex formatting for large word immediate, got %s", s)
	}
}

func TestDecodeCriticalISAFixes(t *testing.T) {
	cases := []struct {
		name     string
		op       uint16
		ext      []byte
		wantMn   string
		wantOps  string
		wantUsed int
	}{
		// Scc must not be misdecoded as DBcc for EA modes 3, 5, 7.
		{"Scc_PostInc", 0x57D8, nil, "seq", "(a0)+", 0},
		{"Scc_Disp", 0x56E8, []byte{0x00, 0x04}, "sne", "4(a0)", 2},
		{"Scc_AbsLong", 0x50F9, []byte{0x00, 0x01, 0x23, 0x45}, "st", "$12345.l", 4},

		// MOVE immediate sizes.
		{"MoveW_Imm", 0x303C, []byte{0x12, 0x34}, "move.w", "#$1234,d0", 2},
		{"MoveB_Imm", 0x103C, []byte{0x00, 0xFE}, "move.b", "#-2,d0", 2},
		{"MoveaW_Imm", 0x307C, []byte{0x12, 0x34}, "movea.w", "#$1234,a0", 2},
		{"MoveaB_Illegal", 0x1040, nil, "dc.w", "0x1040", 0},

		// MULU/MULS/DIVU/DIVS across d0-d3 and d4-d7.
		{"Mulu_D0", 0xC0C1, nil, "mulu.w", "d1,d0", 0},
		{"Muls_D0", 0xC1C1, nil, "muls.w", "d1,d0", 0},
		{"Mulu_D4", 0xC8C1, nil, "mulu.w", "d1,d4", 0},
		{"Muls_D4", 0xC9C1, nil, "muls.w", "d1,d4", 0},
		{"Divu_D0", 0x80C1, nil, "divu.w", "d1,d0", 0},
		{"Divs_D0", 0x81C1, nil, "divs.w", "d1,d0", 0},
		{"Divu_D5", 0x8AC1, nil, "divu.w", "d1,d5", 0},
		{"Divs_D5", 0x8BC1, nil, "divs.w", "d1,d5", 0},

		// ADDA/SUBA/CMPA word and long.
		{"AddaW_Imm", 0xD0FC, []byte{0x12, 0x34}, "adda.w", "#$1234,a0", 2},
		{"AddaL_Imm", 0xD1FC, []byte{0x00, 0x01, 0x00, 0x00}, "adda.l", "#$10000,a0", 4},
		{"SubaW_D1", 0x90C1, nil, "suba.w", "d1,a0", 0},
		{"SubaL_D1", 0x91C1, nil, "suba.l", "d1,a0", 0},
		{"CmpaW_D1", 0xB0C1, nil, "cmpa.w", "d1,a0", 0},
		{"CmpaL_A1_A0", 0xB1C9, nil, "cmpa.l", "a1,a0", 0},

		// ADDX/SUBX, ABCD/SBCD, CHK, EXG.
		{"Addx_Reg", 0xD340, nil, "addx.w", "d0,d1", 0},
		{"Addx_PreDec", 0xD348, nil, "addx.w", "-(a0),-(a1)", 0},
		{"Subx_PreDec", 0x9388, nil, "subx.l", "-(a0),-(a1)", 0},
		{"Abcd_Reg", 0xC300, nil, "abcd", "d0,d1", 0},
		{"Abcd_PreDec", 0xC308, nil, "abcd", "-(a0),-(a1)", 0},
		{"Sbcd_Reg", 0x8300, nil, "sbcd", "d0,d1", 0},
		{"Chk_D1_D0", 0x4181, nil, "chk.w", "d1,d0", 0},
		{"Exg_D0_D1", 0xC141, nil, "exg", "d0,d1", 0},

		// Register and memory shifts/rotates.
		{"LslW_Imm2_D3", 0xE54B, nil, "lsl.w", "#2,d3", 0},
		{"LslW_RegD2_D3", 0xE56B, nil, "lsl.w", "d2,d3", 0},
		{"LslW_Mem", 0xE3D0, nil, "lsl.w", "(a0)", 0},
		{"RorW_Mem", 0xE6D0, nil, "ror.w", "(a0)", 0},
		{"RoxlW_Mem_AbsL", 0xE5F9, []byte{0x00, 0x00, 0x20, 0x00}, "roxl.w", "$2000.l", 4},

		// Illegal size==3, illegal MOVEQ bit 8==1, and illegal EA modes.
		{"Ori_Size3", 0x00C0, nil, "dc.w", "0x00c0", 0},
		{"Clr_Size3", 0x42C0, nil, "dc.w", "0x42c0", 0},
		{"Moveq_Bit8", 0x7101, nil, "dc.w", "0x7101", 0},
		{"Jsr_DataReg_Illegal", 0x4E80, nil, "dc.w", "0x4e80", 0},
		{"ClrB_AddrReg_Illegal", 0x4208, nil, "dc.w", "0x4208", 0},
		{"AsrW_Mem_DataReg_Illegal", 0xE0C0, nil, "dc.w", "0xe0c0", 0},
		{"TstB_InvalidEA77", 0x4A3F, nil, "dc.w", "0x4a3f", 0},
		{"Movem_EmptyMask", 0x48E7, []byte{0x00, 0x00}, "dc.w", "0x48e7", 0},
		{"Bra_FF_MC68000", 0x60FF, []byte{0x4E, 0x71, 0x4E, 0x75}, "bra", "-1", 0},
		{"Link_SignedDisp", 0x4E56, []byte{0xFF, 0xF0}, "link", "a6,#-16", 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mn, ops, used := Decode(tc.op, 0, tc.ext)
			if mn != tc.wantMn || ops != tc.wantOps || used != tc.wantUsed {
				t.Fatalf("op 0x%04X: got (%q, %q, %d), want (%q, %q, %d)",
					tc.op, mn, ops, used, tc.wantMn, tc.wantOps, tc.wantUsed)
			}
		})
	}
}

func TestDisassembleControlFlowAndSafety(t *testing.T) {
	// Unsigned static bit number >= 0x80 must format as positive (#128), not #-128.
	mn, ops, used := Decode(0x0800, 0, []byte{0x00, 0x80})
	if mn != "btst" || ops != "#128,d0" || used != 2 {
		t.Fatalf("btst #128,d0: got (%q, %q, %d)", mn, ops, used)
	}

	// Negative pc must not panic.
	if _, _, _ = Decode(0x4E71, -1, nil); false {
	}
	if s, u := DecodeEA(0x3C, -1, nil, 1); s != "?" || u != 0 {
		t.Fatalf("DecodeEA negative pc: got (%q, %d)", s, u)
	}

	// MOVEM (4,pc),d0-d1 at 0x0000 targets 0x0000 + 4 + 4 = 0x0008 (not 0x0006).
	movemCode := []byte{
		0x4C, 0xFA, 0x00, 0x03, 0x00, 0x04, // 0x0000: movem.l (4,pc),d0-d1 -> loc_0008
		0x4E, 0x75, // 0x0006: rts
		0x12, 0x34, 0x56, 0x78, // 0x0008: data
	}
	out, err := Disassemble(movemCode)
	if err != nil {
		t.Fatalf("Disassemble movem failed: %v", err)
	}
	if !strings.Contains(out, "loc_0008") || !strings.Contains(out, "loc_0008:") {
		t.Fatalf("expected MOVEM PC-relative target loc_0008, got:\n%s", out)
	}

	// Out-of-bounds JSR target must remain literal $1000.l (not rewritten to EOF label).
	oobCode := []byte{0x4E, 0xB9, 0x00, 0x00, 0x10, 0x00, 0x4E, 0x75}
	out, err = Disassemble(oobCode)
	if err != nil {
		t.Fatalf("Disassemble oob jsr failed: %v", err)
	}
	if !strings.Contains(out, "$1000.l") || strings.Contains(out, "sub_1000:") {
		t.Fatalf("expected literal $1000.l without EOF label, got:\n%s", out)
	}

	// Odd non-zero byte before 5 zero bytes must emit even dc.b (2 bytes) + ds.l 1 (4 bytes) = 6 bytes.
	dataOut := analyzeAndFormatData([]byte{0x41, 0x00, 0x00, 0x00, 0x00, 0x00})
	if !strings.Contains(dataOut, "dc.b    $41,$00") || !strings.Contains(dataOut, "ds.l    1") {
		t.Fatalf("expected even dc.b + ds.l 1, got:\n%s", dataOut)
	}

	// Non-zero upper byte in ori.b #0,d0 (0x0000 0xFF00 x2) must NOT collapse to ds.l.
	out, err = Disassemble([]byte{0x00, 0x00, 0xFF, 0x00, 0x00, 0x00, 0xFF, 0x00})
	if err != nil {
		t.Fatalf("Disassemble failed: %v", err)
	}
	if len(out) == 0 {
		t.Fatalf("unexpected empty output")
	}
	for _, bad := range []string{"ds.l", "ds.w", "ds.b"} {
		if containsString(out, bad) {
			t.Fatalf("non-zero 0x0000 0xFF00 wrongly collapsed to %s:\n%s", bad, out)
		}
	}

	// Backward PC-relative reference must emit its label definition.
	// 0x0000: nop (4E71), 0x0002: lea (-4,pc),a0 (41FA FFFC), 0x0006: rts (4E75)
	out, err = Disassemble([]byte{0x4E, 0x71, 0x41, 0xFA, 0xFF, 0xFC, 0x4E, 0x75})
	if err != nil {
		t.Fatalf("Disassemble backward PC-rel failed: %v", err)
	}
	if !containsString(out, "loc_0000:") || !containsString(out, "lea      loc_0000,a0") {
		t.Fatalf("expected backward PC-rel label loc_0000:\n%s", out)
	}
}

func containsString(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexString(s, sub) >= 0)
}

func indexString(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
