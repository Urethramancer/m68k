package cpu

// CPU memory and registers.
type CPU struct {
	// D is for data registers.
	D [8]uint32
	// A is for address registers. A7 is the current stack pointer.
	A [8]uint32
	// PC is the program counter.
	PC uint32
	// USP is the user stack pointer.
	USP uint32
	// SSP is the supervisor stack pointer.
	SSP uint32
	// SR is the status register.
	SR uint16
	// ISP is the interrupt stack pointer.
	ISP uint32

	// Memory
	Mem []byte
	// Cache for instructions.
	ICache map[uint32]uint32

	// Cycles count.
	Cycles int32
	// Running or not.
	Running bool
}

// Status register flags.
const (
	// SRC is the carry flag.
	SRC = 1 << 0
	// SRV is the overflow flag.
	SRV = 1 << 1
	// SRZ is the zero flag.
	SRZ = 1 << 2
	// SRN is the negative flag.
	SRN = 1 << 3
	// SRX is the extend flag.
	SRX = 1 << 4
	// SRI0 is interrupt mask bit 0.
	SRI0 = 1 << 8
	// SRI1 is interrupt mask bit 1.
	SRI1 = 1 << 9
	// SRI2 is interrupt mask bit 2.
	SRI2 = 1 << 10
	// SRS is the supervisor state flag.
	SRS = 1 << 13
	// SRT is the trace mode flag.
	SRT = 1 << 15
	// SRI combines all interrupt mask bits.
	SRI = SRI0 | SRI1 | SRI2
)

// New creates a new CPU instance with given memory size and MC68000 reset SR (supervisor mode, IPL 7).
func New(memsize, cachesize int) *CPU {
	if memsize < 0 {
		memsize = 0
	}
	if cachesize < 0 {
		cachesize = 0
	}
	return &CPU{
		SR:      SRS | SRI,
		Mem:     make([]byte, memsize),
		ICache:  make(map[uint32]uint32, cachesize),
		Running: false,
	}
}
