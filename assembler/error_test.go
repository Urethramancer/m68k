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
			src:  "loop:\n\tnop\n\tdbra.b d0,loop\n\tnop",
			want: []byte{0x4E, 0x71, 0x51, 0xC8, 0xFF, 0xFC, 0x4E, 0x71},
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
