// assemble.go — added per-stream lastUpdate + SnapshotPending()
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sender/internal"
	"strings"
	"time"

	"github.com/klauspost/reedsolomon"
)

type Assembler struct {
	enc       reedsolomon.Encoder
	p         internal.RSParams
	outdir    string
	streams   map[uint32]*fileState
	completed map[uint32]time.Time
}

type fileState struct {
	streamID   uint32
	hash       [32]byte
	size       uint64
	partPath   string
	finalPath  string
	f          *os.File
	written    uint64
	blocks     map[uint32]*blockState
	start      time.Time
	lastUpdate time.Time
}

type blockState struct {
	offset uint64
	total  int
	got    int
	shards [][]byte
	done   bool
}

func NewAssembler(enc reedsolomon.Encoder, p internal.RSParams, outdir string) *Assembler {
	return &Assembler{
		enc:       enc,
		p:         p,
		outdir:    outdir,
		streams:   make(map[uint32]*fileState),
		completed: make(map[uint32]time.Time),
	}
}

func (a *Assembler) Ingest(pkt []byte) error {
	h, payload, err := internal.Unmarshal(pkt)
	if err != nil {
		return err
	}
	if h.Magic != internal.WireMagic || h.Version != internal.WireVer {
		return fmt.Errorf("bad magic/ver")
	}
	if int(h.TotalShards) <= 0 {
		return fmt.Errorf("bad totals")
	}

	// if stream is already finalized, ignore packet
	if _, ok := a.completed[h.StreamID]; ok {
		return nil
	}

	if (h.Flags & internal.FlagMeta) != 0 {
		name := cleanName(string(payload))
		if name == "" {
			name = "unnamed.bin"
		}
		fs := a.streams[h.StreamID]
		if fs == nil {
			part := filepath.Join(a.outdir, name+".part")
			final := filepath.Join(a.outdir, name)
			f, err := os.OpenFile(part, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o644)
			if err != nil {
				return err
			}
			if err := f.Truncate(int64(h.FileSize)); err != nil {
				_ = f.Close()
				return err
			}
			fs = &fileState{
				streamID:   h.StreamID,
				hash:       h.FileHash,
				size:       h.FileSize,
				partPath:   part,
				finalPath:  final,
				f:          f,
				blocks:     make(map[uint32]*blockState),
				start:      time.Now(),
				lastUpdate: time.Now(),
			}
			a.streams[h.StreamID] = fs
			fmt.Printf("stream %x: META name=%q size=%d -> %s\n",
				fs.streamID, name, fs.size, fs.partPath)
		} else {
			base := filepath.Base(fs.finalPath)
			fallback := fmt.Sprintf("%x.bin", fs.streamID)
			if base == fallback {
				fs.finalPath = filepath.Join(a.outdir, name)
			}
		}
		return nil
	}

	fs := a.streams[h.StreamID]
	if fs == nil {
		fallbackBase := fmt.Sprintf("%x", h.StreamID)
		part := filepath.Join(a.outdir, fallbackBase+".part")
		final := filepath.Join(a.outdir, fallbackBase+".bin")
		f, err := os.OpenFile(part, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		if err := f.Truncate(int64(h.FileSize)); err != nil {
			_ = f.Close()
			return err
		}
		fs = &fileState{
			streamID:   h.StreamID,
			hash:       h.FileHash,
			size:       h.FileSize,
			partPath:   part,
			finalPath:  final,
			f:          f,
			blocks:     make(map[uint32]*blockState),
			start:      time.Now(),
			lastUpdate: time.Now(),
		}
		a.streams[h.StreamID] = fs
		fmt.Printf("stream %x: NEW (no META) size=%d -> %s\n",
			fs.streamID, fs.size, fs.partPath)
	}

	b := fs.blocks[h.BlockIdx]
	if b == nil {
		b = &blockState{
			offset: h.Offset,
			total:  int(h.TotalShards),
			shards: make([][]byte, int(h.TotalShards)),
		}
		fs.blocks[h.BlockIdx] = b
	}

	if b.shards[h.ShardIdx] == nil && len(payload) > 0 {
		cp := make([]byte, len(payload))
		copy(cp, payload)
		b.shards[h.ShardIdx] = cp
		b.got++
		fs.lastUpdate = time.Now()
	} else if len(payload) > 0 {
		fmt.Printf("stream %x: duplicate shard block=%d shard=%d (got=%d/%d)\n",
			fs.streamID, h.BlockIdx, h.ShardIdx, b.got, a.p.DataShards)
	}

	if !b.done && b.got >= a.p.DataShards {
		if err := a.reconstructAndWrite(fs, b); err != nil {
			return err
		}
		b.done = true
		for i := range b.shards {
			b.shards[i] = nil
		}
		b.shards = nil
		delete(fs.blocks, h.BlockIdx)
		if fs.written >= fs.size {
			return a.tryFinalize(fs)
		}
	}
	return nil
}

func (a *Assembler) reconstructAndWrite(fs *fileState, b *blockState) error {
	shards := make([][]byte, b.total)
	for i := 0; i < b.total; i++ {
		shards[i] = b.shards[i]
	}
	if err := a.enc.ReconstructData(shards); err != nil {
		return fmt.Errorf("reconstruct: %w", err)
	}

	blockBytes := int64(a.p.DataShards * a.p.ShardSize)
	remain := int64(fs.size) - int64(b.offset)
	if remain < blockBytes {
		blockBytes = remain
	}

	var toWrite = blockBytes
	var written int64
	for i := 0; i < a.p.DataShards && toWrite > 0; i++ {
		chunk := shards[i]
		need := int64(len(chunk))
		if need > toWrite {
			need = toWrite
		}
		if need > 0 {
			if _, err := fs.f.WriteAt(chunk[:need], int64(b.offset)+written); err != nil {
				return fmt.Errorf("write: %w", err)
			}
			written += need
			toWrite -= need
		}
	}

	fs.written += uint64(blockBytes)
	fs.lastUpdate = time.Now()

	// progress logging removed in favor of main loop polling
	// fmt.Printf("stream %x: wrote block off=%d bytes=%d (N=%d,K=%d) progress=%d/%d (%.2f%%)\n",
	// 	fs.streamID, b.offset, blockBytes, a.p.DataShards, a.p.ParityShards,
	// 	fs.written, fs.size, progress)
	return nil
}

func (a *Assembler) tryFinalize(fs *fileState) error {
	if fs.f != nil {
		_ = fs.f.Sync()
		_ = fs.f.Close()
		fs.f = nil
	}
	h, err := internal.SHA256File(fs.partPath)
	if err != nil {
		return err
	}
	if h != fs.hash {
		fmt.Printf("❌ Integrity check FAILED for stream %x\n", fs.streamID)
		fmt.Printf("   Expected: %x\n   Got:      %x\n", fs.hash, h)
		return fmt.Errorf("final hash mismatch for stream %x", fs.streamID)
	}
	if err := os.Rename(fs.partPath, fs.finalPath); err != nil {
		return err
	}
	elapsed := time.Since(fs.start)
	mb := float64(fs.size) / (1024 * 1024)
	mbps := (8 * mb) / elapsed.Seconds()
	fmt.Printf("✅ Integrity OK: SHA256 verified successfully\n")
	fmt.Printf("finalized stream=%x size=%dB (%.1f MiB) in %v (avg %.2f Mb/s) -> %s\n",
		fs.streamID, fs.size, mb, elapsed, mbps, fs.finalPath)
	
	// tombstone: prevent late packets from reviving this stream
	a.completed[fs.streamID] = time.Now()
	delete(a.streams, fs.streamID)
	return nil
}

func cleanName(s string) string {
	s = strings.TrimSpace(s)
	s = filepath.Base(s)
	if s == "" || s == "." || s == "/" {
		return ""
	}
	return s
}

// SnapshotPending returns a human-readable summary of each stream’s pending blocks
// and missing shard counts, plus how long since last progress.
func (a *Assembler) SnapshotPending() string {
	if len(a.streams) == 0 {
		return ""
	}
	var sb strings.Builder
	now := time.Now()
	for _, fs := range a.streams {
		blockBytes := uint64(a.p.DataShards * a.p.ShardSize)
		totalBlocks := int((fs.size + blockBytes - 1) / blockBytes)

		pending := 0
		worstMissing := 0
		var worstIdx uint32
		var lines int

		for idx, b := range fs.blocks {
			need := a.p.DataShards - b.got
			if need < 0 {
				need = 0
			}
			if need > 0 && !b.done {
				pending++
				if need > worstMissing {
					worstMissing = need
					worstIdx = idx
				}
				if lines < 8 {
					sb.WriteString(fmt.Sprintf("  block=%d off=%d got=%d/%d (missing=%d)\n",
						idx, b.offset, b.got, a.p.DataShards, need))
					lines++
				}
			}
		}

		stalled := now.Sub(fs.lastUpdate)
		pct := 0.0
		if fs.size > 0 {
			pct = 100 * float64(fs.written) / float64(fs.size)
		}

		sb.WriteString(fmt.Sprintf(
			"stream=%08x size=%d written=%d (%.2f%%) blocks(pending=%d/total~%d) stalled=%v\n",
			fs.streamID, fs.size, fs.written, pct, pending, totalBlocks, stalled.Round(time.Millisecond),
		))
		if pending > 0 {
			sb.WriteString(fmt.Sprintf("  worst block=%d missing=%d shards\n", worstIdx, worstMissing))
		}
	}
	return sb.String()
}
