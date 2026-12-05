package assembler

import (
	"bytes"
	"strings"
	"testing"
)

func TestTwoPassLayoutAndExpressions(t *testing.T) {
	tests := []struct {
		name string
		src  string
		base uint32
		want []byte
	}{
		{
			name: "ForwardEquInInstruction",
			src:  "move.w #VAL,d0\nmove.w OFF(a0),d1\nVAL equ $1234\nOFF .equ 8",
			base: 0x1000,
			want: []byte{0x30, 0x3C, 0x12, 0x34, 0x32, 0x28, 0x00, 0x08},
		},
		{
			name: "EquReferencingLabelsAndImmLabel",
			src:  "start:\nmove.l #end,d0\nmove.w #SIZE,d1\nend:\nSIZE equ end-start",
			base: 0x1000,
			// move.l #$100A,d0 (6B) + move.w #10,d1 (4B) => end = 0x100A, SIZE = 10
			want: []byte{0x20, 0x3C, 0x00, 0x00, 0x10, 0x0A, 0x32, 0x3C, 0x00, 0x0A},
		},
		{
			name: "BareEquAbsoluteAddress",
			src:  "IO_SHORT equ $100\nIO_LONG equ $20000\nmove.w IO_SHORT,d0\nmove.w IO_LONG,d1",
			base: 0x1000,
			want: []byte{0x30, 0x38, 0x01, 0x00, 0x32, 0x39, 0x00, 0x02, 0x00, 0x00},
		},
		{
			name: "ParenLabelAbsShortAndLong",
			src:  "move.w (target).w,d0\nmove.w (target).l,d1\ntarget: nop",
			base: 0x1000,
			// 4B + 6B = 10B => target = 0x100A
			want: []byte{0x30, 0x38, 0x10, 0x0A, 0x32, 0x39, 0x00, 0x00, 0x10, 0x0A, 0x4E, 0x71},
		},
		{
			name: "UnaryNegSymbolAndExprPCRel",
			src:  "FOO equ 4\nmove.w #-FOO,d0\nmove.w -FOO(a0),d1\nlea target+2(pc),a1\ntarget: nop\nnop",
			base: 0x1000,
			// move.w #-4,d0 (4B @ 1000), move.w -4(a0),d1 (4B @ 1004),
			// lea target+2(pc),a1 (4B @ 1008; offsetPC=100A, target=100C, target+2=100E => disp=4)
			want: []byte{
				0x30, 0x3C, 0xFF, 0xFC,
				0x32, 0x28, 0xFF, 0xFC,
				0x43, 0xFA, 0x00, 0x04,
				0x4E, 0x71, 0x4E, 0x71,
			},
		},
		{
			name: "BranchToLabelNamedEqu",
			src:  "bra equ\nnop\nequ: rts",
			base: 0x1000,
			want: []byte{0x60, 0x02, 0x4E, 0x71, 0x4E, 0x75},
		},
		{
			name: "OrgAfterShrinkingForwardBranch",
			// Pass 1 sizes bra as 4B (pc=1004 + nop 2B = 1006 > 1004), Pass 2 shrinks bra to 2B (pc=1004 == org $1004).
			src:  "bra target\nnop\norg $1004\ntarget: rts",
			base: 0x1000,
			want: []byte{0x60, 0x02, 0x4E, 0x71, 0x4E, 0x75},
		},
		{
			name: "LeadingOrgAfterLabelPads",
			src:  "start:\norg $1004\nnop",
			base: 0x1000,
			want: []byte{0x00, 0x00, 0x00, 0x00, 0x4E, 0x71},
		},
	}

	for _, tc := range tests {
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

func TestTwoPassLayoutRejections(t *testing.T) {
	tests := []struct {
		name    string
		src     string
		wantErr string
	}{
		{"DuplicateLabelDifferentPC", "foo: nop\nfoo: nop", "duplicate label"},
		{"DuplicateLabelSamePC", "foo:\nfoo: nop", "duplicate label"},
		{"DuplicateEqu", "X equ 1\nX equ 2\nnop", "duplicate equ"},
		{"LabelEquCollision", "foo: nop\nfoo equ 1", "already defined"},
		{"EquLabelCollision", "foo equ 1\nfoo: nop", "already defined"},
		{"InvalidLabelNumeric", "123: nop", "invalid label name"},
		{"InvalidLabelExpr", "a+b: nop", "invalid label name"},
		{"OutOfRangePCIndexNoOscillation", "lea far(pc,d0.w),a0\nds.b 140\nfar: nop", "out of 8-bit range"},
		{"DoubleHashImmediate", "move.w ##10,d0", "invalid"},
		{"HashInOrg", "org #$1000\nnop", "invalid"},
		{"EmbeddedSignHex", "move.w #$-10,d0", "invalid"},
		{"DoubleSign", "move.w #+-10,d0", "invalid"},
		{"MoveImmToSrOverflow", "move.w #$10000,sr", "out of 16-bit range"},
		{"MoveImmToCcrOverflow", "move.w #$10000,ccr", "out of 16-bit range"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Assemble(tc.src, 0x1000)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(strings.ToLower(err.Error()), tc.wantErr) {
				t.Fatalf("expected error containing %q, got: %v", tc.wantErr, err)
			}
		})
	}
}
