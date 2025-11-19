// router.go — added Snapshot() to dump per-worker pending state
package main

import (
	"fmt"
	"path/filepath"
	"sender/internal"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/reedsolomon"
)

type Router struct {
	workers []*StreamWorker
	count   int
}

type StreamWorker struct {
	mu  sync.Mutex
	asm *Assembler
}

func NewRouter(workerCount int, enc reedsolomon.Encoder, p internal.RSParams, outdir string) *Router {
	workers := make([]*StreamWorker, workerCount)
	for i := 0; i < workerCount; i++ {
		asm := NewAssembler(enc, p, outdir)
		workers[i] = &StreamWorker{
			asm: asm,
		}
	}
	return &Router{
		workers: workers,
		count:   workerCount,
	}
}

func (r *Router) Route(pkt []byte) error {
	if len(pkt) < 8 {
		return r.workers[0].process(pkt)
	}
	streamID := uint32(pkt[4])<<24 | uint32(pkt[5])<<16 | uint32(pkt[6])<<8 | uint32(pkt[7])
	workerIdx := streamID % uint32(r.count)
	return r.workers[workerIdx].process(pkt)
}

func (w *StreamWorker) process(pkt []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.asm.Ingest(pkt)
}

func (r *Router) ActiveWorkers() int {
	active := 0
	for _, w := range r.workers {
		w.mu.Lock()
		if len(w.asm.streams) > 0 {
			active++
		}
		w.mu.Unlock()
	}
	return active
}

// Snapshot collects pending/missing information from all workers/streams.
func (r *Router) Snapshot() string {
	var sb strings.Builder
	active := 0
	for i, w := range r.workers {
		w.mu.Lock()
		snap := w.asm.SnapshotPending()
		if snap != "" {
			active++
			sb.WriteString(fmt.Sprintf("worker #%d\n%s\n", i, snap))
		}
		w.mu.Unlock()
	}
	if active == 0 {
		sb.WriteString("no active streams\n")
	} else {
		sb.WriteString(fmt.Sprintf("active workers: %d/%d\n", active, r.count))
	}
	return sb.String()
}

type ProgressInfo struct {
	Name    string
	Size    uint64
	Written uint64
	Start   time.Time
}

func (r *Router) PollProgress() []ProgressInfo {
	var infos []ProgressInfo
	for _, w := range r.workers {
		w.mu.Lock()
		for _, fs := range w.asm.streams {
			name := filepath.Base(fs.finalPath)
			if name == "." || name == "/" {
				name = filepath.Base(fs.partPath)
			}
			infos = append(infos, ProgressInfo{
				Name:    name,
				Size:    fs.size,
				Written: fs.written,
				Start:   fs.start,
			})
		}
		w.mu.Unlock()
	}
	return infos
}
