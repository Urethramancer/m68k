package assembler

import (
	"bytes"
	"testing"
)

func TestAssemblerErrors(t *testing.T) {
	tests := []string{
		"move.x d0,d1",        // invalid size
		"move #$100000000,d0", // immediate too large for move.l
		"dc.w $zzzz",          // invalid hex
		"movem d0-d8,d0",      // invalid register range
		"bra label",           // undefined label (no label present)
		"org",                 // missing address operand
		"ds.b -1",             // negative storage count
		"add.w (a0),(a1)",     // memory-to-memory add
		"and.w (a0),(a1)",     // memory-to-memory and
		"moveq #200,d0",       // moveq out of range
		"movea.l d0,d1",       // movea non-An dst
		"move.w d0,#$10",      // move to immediate
		"lea d0,a0",           // lea non-control EA
		"move sr",             // missing second operand
		"andi #$ff,usp",       // invalid status reg
		"dc.b \"unterminated", // unterminated string
		"move.s d0,d1",        // .s invalid on non-branch
	}

	for _, src := range tests {
		if _, err := Assemble(src, 0); err == nil {
			t.Errorf("expected error for input: %q", src)
		}
	}
}

func TestAssemblerCriticalEncodings(t *testing.T) {
	cases := []struct {
		name string
		src  string
		base uint32
		want []byte
	}{
		{
			name: "CMPI_L_SmallImm",
			src:  "cmpi.l #$10,d0",
			want: []byte{0x0C, 0x80, 0x00, 0x00, 0x00, 0x10},
		},
		{
			name: "ANDI_L_SmallImm",
			src:  "andi.l #1,d0",
			want: []byte{0x02, 0x80, 0x00, 0x00, 0x00, 0x01},
		},
		{
			name: "AbsLong_Above7FFF",
			src:  "move.w $8000,d0",
			want: []byte{0x30, 0x39, 0x00, 0x00, 0x80, 0x00},
		},
		{
			name: "BTST_Imm_PCRel",
			src:  "btst #3,target(pc)\ntarget: dc.w $1234",
			want: []byte{0x08, 0x3A, 0x00, 0x03, 0x00, 0x02, 0x12, 0x34},
		},
		{
			name: "MOVEM_Load_PCRel",
			src:  "movem.w target(pc),d0-d1\ntarget: dc.w $1234",
			want: []byte{0x4C, 0xBA, 0x00, 0x03, 0x00, 0x02, 0x12, 0x34},
		},
		{
			name: "Even_OddBase",
			src:  ".even\nnop",
			base: 1,
			want: []byte{0x00, 0x4E, 0x71},
		},
		{
			name: "DBcc_SizeStable",
			src:  "loop:\n\tnop\n\tdbra.w d0,loop\n\tnop",
			want: []byte{0x4E, 0x71, 0x51, 0xC8, 0xFF, 0xFC, 0x4E, 0x71},
		},
		{
			name: "NegHexAndQuoteHandling",
			src:  "move.b #',',d0 ; comment\nmove.w #-$10,d1\ndc.b \"a;b\",0",
			want: []byte{0x10, 0x3C, 0x00, 0x2C, 0x32, 0x3C, 0xFF, 0xF0, 'a', ';', 'b', 0x00},
		},
		{
			name: "OrgZeroPadding",
			src:  "nop\norg $1006\ntarget: nop",
			base: 0x1000,
			want: []byte{0x4E, 0x71, 0x00, 0x00, 0x00, 0x00, 0x4E, 0x71},
		},
		{
			name: "SPSymbolPreserved",
			src:  "sp equ 42\nmove.w #sp,d0",
			want: []byte{0x30, 0x3C, 0x00, 0x2A},
		},
		{
			name: "LabelColonEqu",
			src:  "FOO: equ 7\nmoveq #FOO,d0",
			want: []byte{0x70, 0x07},
		},
		{
			name: "PCIndexedLabel",
			src:  "move.w table(pc,d0.w),d1\nnop\ntable: dc.w $1234",
			want: []byte{0x32, 0x3B, 0x00, 0x04, 0x4E, 0x71, 0x12, 0x34},
		},
		{
			name: "DcWordCharAndEscapes",
			src:  "dc.w 'A'\ndc.b \"a\\\"b\",0",
			want: []byte{0x00, 'A', 'a', '"', 'b', 0x00},
		},
		{
			name: "DcLongLabelRef",
			src:  "dc.l target\ntarget: nop",
			base: 0x1000,
			want: []byte{0x00, 0x00, 0x10, 0x04, 0x4E, 0x71},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Assemble(tc.src, tc.base)
			if err != nil {
				t.Fatalf("Assemble failed: %v", err)
			}
			if !bytes.Equal(got, tc.want) {
				t.Fatalf("got % X, want % X", got, tc.want)
			}
		})
	}
}

func TestAssemblerNitpickRejections(t *testing.T) {
	invalid := []struct {
		name string
		src  string
		base uint32
	}{
		{"OrgBackwards", "nop\nnop\norg $1002", 0x1000},
		{"JmpDataReg", "jmp d0", 0},
		{"AddqImmediateDst", "addq.w #1, #$10", 0},
		{"AddiImmediateDst", "addi.w #1, #$10", 0},
		{"AddMemImmediateDst", "add.w d0, #$10", 0},
		{"MuluAddrReg", "mulu a0, d0", 0},
		{"MoveAddrToSr", "move a0, sr", 0},
		{"MoveSrToAddr", "move sr, a0", 0},
		{"BraLong", "bra.l target\ntarget: nop", 0},
		{"RtsExtraOperand", "rts d0", 0},
		{"PCRelDispOutOfRange", "lea 40000(pc), a0", 0},
		{"LinkUnsignedOverflow", "link a6, #32768", 0},
		{"BitNumNegative", "bset #-1, d0", 0},
		{"EmptyLabel", ": nop", 0},
		{"MultiCharLiteral", "move.b #'ab', d0", 0},
		{"OddInstructionAfterDsB", "ds.b 1\nnop", 0},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Assemble(tc.src, tc.base); err == nil {
				t.Fatalf("expected error for %q, got nil", tc.src)
			}
		})
	}
}
