package internal

import (
	"github.com/klauspost/reedsolomon"
	"github.com/zeebo/blake3"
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

func Hash(b []byte) [32]byte { return blake3.Sum256(b) }
