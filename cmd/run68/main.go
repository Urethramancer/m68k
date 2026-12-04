package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Urethramancer/m68k/assembler"
	"github.com/Urethramancer/m68k/vm"
)

var (
	version = "dev"
	date    = "unknown"

	// Configuration flags
	showVersion = flag.Bool("version", false, "Show version information.")
	loadAddress = flag.String("load", "0", "Load address for binary and assembly files (hex).")
	pcAddress   = flag.String("pc", "", "Initial program counter (hex), defaults to load address.")
	maxCycles   = flag.Int("cycles", 1000000, "Maximum number of instructions to execute.")

	// Register value flags
	regD [8]string
	regA [8]string
)

func init() {
	// Dynamically create flags for all 16 general-purpose registers
	for i := 0; i < 8; i++ {
		flag.StringVar(&regD[i], fmt.Sprintf("d%d", i), "", fmt.Sprintf("Set initial value for data register D%d (hex).", i))
		flag.StringVar(&regA[i], fmt.Sprintf("a%d", i), "", fmt.Sprintf("Set initial value for address register A%d (hex).", i))
	}
}

func main() {
	log.SetFlags(0)
	flag.Parse()

	if *showVersion {
		fmt.Printf("run68 %s (%s)\n", version, date)
		return
	}

	// We need exactly one non-flag argument: the filename
	if flag.NArg() != 1 {
		log.Println("Usage: run68 [options] <filename>")
		flag.PrintDefaults()
		os.Exit(1)
	}
	filename := flag.Arg(0)

	v := vm.New(16*1024*1024, 1024) // 16MB RAM

	// Set registers from command-line flags
	err := setRegisters(v)
	if err != nil {
		log.Fatalf("Error setting registers: %v", err)
	}

	startAddress, err := parseHexUint32(*loadAddress)
	if err != nil {
		log.Fatalf("Invalid load address %q: %v", *loadAddress, err)
	}

	// Load code based on file extension
	var code []byte
	ext := strings.ToLower(filepath.Ext(filename))

	switch ext {
	case ".asm", ".s":
		log.Printf("Assembling %s...", filename)
		sourceBytes, err := os.ReadFile(filename)
		if err != nil {
			log.Fatalf("Couldn't read source file: %v", err)
		}
		code, err = assembler.Assemble(string(sourceBytes), startAddress)
		if err != nil {
			log.Fatalf("Assembly failed: %v", err)
		}
		if err := v.LoadCode(startAddress, code); err != nil {
			log.Fatalf("Failed to load code: %v", err)
		}

	case ".bin", ".m68":
		log.Printf("Loading binary %s...", filename)
		code, err = os.ReadFile(filename)
		if err != nil {
			log.Fatalf("Couldn't read binary file: %v", err)
		}
		if err := v.LoadCode(startAddress, code); err != nil {
			log.Fatalf("Failed to load binary: %v", err)
		}

	default:
		log.Fatalf("Unknown file extension: %s. Use .asm, .s, .bin, or .m68", ext)
	}

	// Set program counter, overriding load address if specified
	if *pcAddress != "" {
		pc, err := parseHexUint32(*pcAddress)
		if err != nil {
			log.Fatalf("Invalid program counter %q: %v", *pcAddress, err)
		}
		v.CPU.PC = pc
	} else {
		v.CPU.PC = startAddress
	}

	log.Printf("Loaded %d bytes. Execution starts at 0x%08X", len(code), v.CPU.PC)
	fmt.Println("\n--- CPU State Before Execution ---")
	v.DumpRegisters()

	// --- Execution Loop ---
	v.CPU.Running = true
	var executedCycles int
	for executedCycles = 0; executedCycles < *maxCycles; executedCycles++ {
		if !v.CPU.Running {
			break
		}
		pcBefore := v.CPU.PC
		err := v.CPU.Execute()
		if err != nil {
			fmt.Println("\n--- CPU State at Failure ---")
			v.DumpRegisters()
			log.Fatalf("\nCPU execution failed after %d instructions: %s at 0x%08X",
				executedCycles+1, err, pcBefore)
		}
	}

	fmt.Println("\n--- CPU State After Execution ---")
	v.DumpRegisters()

	if v.CPU.Running {
		log.Fatalf("\nExecution stopped: Maximum instruction count (%d) reached.", *maxCycles)
	}
	log.Printf("\nExecution finished successfully after %d instructions.", executedCycles)
}

func parseHexUint32(s string) (uint32, error) {
	cleaned := strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(cleaned, "0x"), strings.HasPrefix(cleaned, "0X"):
		cleaned = cleaned[2:]
	case strings.HasPrefix(cleaned, "$"):
		cleaned = cleaned[1:]
	}
	val, err := strconv.ParseUint(cleaned, 16, 32)
	if err != nil {
		return 0, err
	}
	return uint32(val), nil
}

// setRegisters parses the string flags and sets CPU registers.
func setRegisters(v *vm.VM) error {
	for i := 0; i < 8; i++ {
		if regD[i] != "" {
			val, err := parseHexUint32(regD[i])
			if err != nil {
				return fmt.Errorf("invalid value for d%d: %w", i, err)
			}
			v.CPU.D[i] = val
		}
		if regA[i] != "" {
			val, err := parseHexUint32(regA[i])
			if err != nil {
				return fmt.Errorf("invalid value for a%d: %w", i, err)
			}
			v.CPU.A[i] = val
		}
	}
	return nil
}
