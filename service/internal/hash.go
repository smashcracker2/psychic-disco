package internal

import (
	"io"
	"os"

	"github.com/zeebo/blake3"
)

func HashFile(filename string) ([32]byte, error) {
	return HashFileWithProgress(filename, nil)
}

// HashFileWithProgress computes BLAKE3 with optional progress callback.
// The callback receives (bytesProcessed, totalSize) and is called periodically.
func HashFileWithProgress(filename string, progress func(int64, int64)) ([32]byte, error) {
	f, err := os.Open(filename)
	if err != nil {
		return [32]byte{}, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return [32]byte{}, err
	}
	size := info.Size()

	h := blake3.New()

	if progress == nil {
		// No progress tracking, use fast path
		if _, err := io.Copy(h, f); err != nil {
			return [32]byte{}, err
		}
	} else {
		// Track progress with custom reader
		pr := &progressReader{
			r:        f,
			total:    size,
			callback: progress,
		}
		if _, err := io.Copy(h, pr); err != nil {
			return [32]byte{}, err
		}
	}

	var hash [32]byte
	copy(hash[:], h.Sum(nil))
	return hash, nil
}

// progressReader wraps an io.Reader and calls a progress callback
type progressReader struct {
	r        io.Reader
	total    int64
	read     int64
	callback func(int64, int64)
}

func (pr *progressReader) Read(p []byte) (int, error) {
	n, err := pr.r.Read(p)
	pr.read += int64(n)
	if pr.callback != nil {
		pr.callback(pr.read, pr.total)
	}
	return n, err
}
