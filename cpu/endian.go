package cpu

import (
	"encoding/binary"
	"unsafe"
)

// IsLittleEndianHost checks if the host system is little-endian.
func IsLittleEndianHost() bool {
	var x uint16 = 1
	return *(*byte)(unsafe.Pointer(&x)) == 1
}

// WordsToBytes converts a slice of 16-bit words to a big-endian byte slice.
func WordsToBytes(words []uint16) []byte {
	out := make([]byte, len(words)*2)
	for i, w := range words {
		binary.BigEndian.PutUint16(out[i*2:], w)
	}
	return out
}

// BytesToWords interprets bytes as big-endian 16-bit words.
// If an odd number of bytes is passed, the final byte is padded with 0.
func BytesToWords(b []byte) []uint16 {
	n := len(b)
	out := make([]uint16, (n+1)/2)
	for i := 0; i < n/2; i++ {
		out[i] = binary.BigEndian.Uint16(b[i*2:])
	}
	if n%2 != 0 {
		out[n/2] = uint16(b[n-1]) << 8
	}
	return out
}
