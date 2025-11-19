package internal

import (
	"crypto/sha256"
	"io"
	"os"
)

func SHA256File(filename string) ([32]byte, error) {
	f, err := os.Open(filename)
	if err != nil {
		return [32]byte{}, err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return [32]byte{}, err
	}

	var hash [32]byte
	copy(hash[:], h.Sum(nil))
	return hash, nil
}
