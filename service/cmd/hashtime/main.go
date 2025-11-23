package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/zeebo/blake3"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: hashtime <filename>")
		os.Exit(1)
	}

	filename := os.Args[1]
	f, err := os.Open(filename)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error opening file: %v\n", err)
		os.Exit(1)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error stat file: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Hashing %s (%d bytes)...\n", filename, info.Size())
	start := time.Now()

	h := blake3.New()
	if _, err := io.Copy(h, f); err != nil {
		fmt.Fprintf(os.Stderr, "Error hashing file: %v\n", err)
		os.Exit(1)
	}

	hash := h.Sum(nil)
	duration := time.Since(start)

	fmt.Printf("Hash: %x\n", hash)
	fmt.Printf("Time: %v\n", duration)

	mb := float64(info.Size()) / (1024 * 1024)
	sec := duration.Seconds()
	if sec > 0 {
		fmt.Printf("Speed: %.2f MiB/s\n", mb/sec)
	}
}
