package internal

import (
	"crypto/sha256"

	"github.com/klauspost/reedsolomon"
)

type RSParams struct {
	DataShards   int
	ParityShards int
	ShardSize    int
}

func NewEncoder(p RSParams) (reedsolomon.Encoder, error) {
	return reedsolomon.New(
		p.DataShards,
		p.ParityShards,
		reedsolomon.WithAutoGoroutines(p.ShardSize),
	)
}

func SHA256(b []byte) [32]byte { return sha256.Sum256(b) }
