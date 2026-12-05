package disassembler_test

import (
	"bytes"
	"testing"

	"github.com/Urethramancer/m68k/assembler"
	"github.com/Urethramancer/m68k/disassembler"
)

func TestRoundTripFidelityEdgeCases(t *testing.T) {
	// Build short forward branch at +126: 60 7E + 63 NOPs (126 bytes) + RTS.
	bra126 := make([]byte, 0, 130)
	bra126 = append(bra126, 0x60, 0x7E)
	for i := 0; i < 63; i++ {
		bra126 = append(bra126, 0x4E, 0x71)
	}
	bra126 = append(bra126, 0x4E, 0x75)

	tests := []struct {
		name string
		code []byte
	}{
		{
			name: "CMPM_BWL",
			code: []byte{0xB1, 0x09, 0xB1, 0x49, 0xB1, 0x89, 0x4E, 0x75},
		},
		{
			name: "DynamicBTSTImmediate",
			code: []byte{0x01, 0x3C, 0x00, 0x05, 0x4E, 0x75},
		},
		{
			name: "LeadingOddZeroAndNonZeroData",
			code: []byte{0x60, 0x04, 0x00, 0x01, 0x02, 0x03, 0x4E, 0x75},
		},
		{
			name: "OddAddressLabelInData",
			code: []byte{0x41, 0xFA, 0x00, 0x05, 0x4E, 0x75, 0x41, 0x42, 0x43, 0x44},
		},
		{
			name: "OutOfBoundsBranch",
			code: []byte{0x60, 0x10, 0x4E, 0x75},
		},
		{
			name: "OutOfBoundsDbcc",
			code: []byte{0x51, 0xC8, 0x00, 0x10, 0x4E, 0x75},
		},
		{
			name: "MidInstructionBranch",
			code: []byte{0x60, 0x00, 0x00, 0x00, 0x4E, 0x75},
		},
		{
			name: "MidInstructionPCRel",
			code: []byte{0x41, 0xFA, 0x00, 0x00, 0x4E, 0x75},
		},
		{
			name: "TruncatedLinkEOF",
			code: []byte{0x4E, 0x50},
		},
		{
			name: "TruncatedBraWordEOF",
			code: []byte{0x60, 0x00},
		},
		{
			name: "StaticBTST_PCRel",
			code: []byte{0x08, 0x3A, 0x00, 0x03, 0x00, 0x04, 0x4E, 0x75, 0xAA, 0x55},
		},
		{
			name: "DynamicBTST_PCRel",
			code: []byte{0x01, 0x3A, 0x00, 0x04, 0x4E, 0x75, 0xAA, 0x55},
		},
		{
			name: "ShortForwardBranchMax126",
			code: bra126,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			asmText, err := disassembler.Disassemble(tc.code)
			if err != nil {
				t.Fatalf("Disassemble failed: %v", err)
			}
			reasm, err := assembler.Assemble(asmText, 0)
			if err != nil {
				t.Fatalf("Assemble failed: %v\nDisassembly:\n%s", err, asmText)
			}
			if !bytes.Equal(reasm, tc.code) {
				t.Fatalf("round-trip mismatch:\nwant: % X\ngot:  % X\nDisassembly:\n%s", tc.code, reasm, asmText)
			}
		})
	}
}
