// rxd/main.go
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"runtime"
	"sender/internal"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/ipv4"
)

func main() {
	var (
		bind     = flag.String("bind", "0.0.0.0:9000", "listen UDP address")
		out      = flag.String("outdir", "./inbox", "directory to store received files")
		n        = flag.Int("n", 10, "data shards (N)")
		k        = flag.Int("k", 3, "parity shards (K)")
		shard    = flag.Int("shard", 1400, "bytes per shard (match sender)")
		workers  = flag.Int("workers", 4, "number of parallel stream workers")
		timeout  = flag.Duration("timeout", 10*time.Second, "no-packet timeout before dumping snapshot")
		qsize    = flag.Int("q", 1_000_000, "ingress queue capacity (packets)")
		readers  = flag.Int("readers", 1, "number of read loops")
		dispatch = flag.Int("dispatch", 8, "number of dispatch goroutines")
	)
	flag.Parse()

	runtime.GOMAXPROCS(0)

	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	addr, err := net.ResolveUDPAddr("udp", *bind)
	if err != nil {
		log.Fatal(err)
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	// try big kernel buffers; make sure sysctls allow it
	if err := conn.SetReadBuffer(256 << 20); err != nil {
		log.Printf("warn: SetReadBuffer failed: %v (raise net.core.rmem_max)", err)
	}

	params := internal.RSParams{DataShards: *n, ParityShards: *k, ShardSize: *shard}
	enc, err := internal.NewEncoder(params)
	if err != nil {
		log.Fatal(err)
	}
	router := NewRouter(*workers, enc, params, *out)

	log.Printf("rxd %s N=%d K=%d shard=%d workers=%d readers=%d dispatch=%d q=%d timeout=%s",
		*bind, *n, *k, *shard, *workers, *readers, *dispatch, *qsize, timeout.String())

	pc := ipv4.NewPacketConn(conn)

	// pre-allocated buffers for batched reads
	const batch = 128
	msgs := make([]ipv4.Message, batch)
	bufs := make([][]byte, batch)
	for i := range bufs {
		bufs[i] = make([]byte, *shard+internal.FrameOverhead)
		msgs[i].Buffers = [][]byte{bufs[i]}
	}

	// slab pool for per-packet copies (keeps GC low)
	var slabPool = sync.Pool{New: func() any { return make([]byte, *shard+internal.FrameOverhead) }}

	// ingress queues (sharded by stream ID) + drop counter
	// divide total qsize by dispatch count to maintain roughly the same total buffering
	perQ := *qsize / *dispatch
	if perQ < 1 {
		perQ = 1
	}
	qs := make([]chan []byte, *dispatch)
	for i := 0; i < *dispatch; i++ {
		qs[i] = make(chan []byte, perQ)
	}
	var dropped atomic.Int64

	// dispatchers: pull from their assigned shard
	for i := 0; i < *dispatch; i++ {
		idx := i
		go func() {
			for pkt := range qs[idx] {
				_ = router.Route(pkt) // errors are logged inside
				// return backing array to pool
				slabPool.Put(pkt[:cap(pkt)])
			}
		}()
	}

	// readers: keep socket drained
	for r := 0; r < *readers; r++ {
		go func() {
			for {
				_ = conn.SetReadDeadline(time.Now().Add(*timeout))

				nread, err := pc.ReadBatch(msgs, 0)
				if err != nil {
					var ne net.Error
					if errors.As(err, &ne) && ne.Timeout() {
						log.Printf("⏱️ no packets in %v — pending:\n%s (drops=%d)",
							*timeout, router.Snapshot(), dropped.Load())
						continue
					}
					log.Fatal(err)
				}

				// enqueue quickly; minimal work in the read loop
				for i := 0; i < nread; i++ {
					n := msgs[i].N
					if n <= 0 {
						continue
					}
					pkt := slabPool.Get().([]byte)
					if cap(pkt) < n {
						pkt = make([]byte, n)
					}
					pkt = pkt[:n]
					copy(pkt, bufs[i][:n])

					// determine shard based on stream ID (bytes 4-7)
					// if packet is too short, default to shard 0
					shardIdx := 0
					if n >= 8 {
						// BigEndian streamID
						streamID := uint32(pkt[4])<<24 | uint32(pkt[5])<<16 | uint32(pkt[6])<<8 | uint32(pkt[7])
						shardIdx = int(streamID % uint32(*dispatch))
					}

					select {
					case qs[shardIdx] <- pkt:
					default:
						// queue overflow: drop oldest to make room (or just count drop)
						dropped.Add(1)
						// try non-blocking drop-then-push to keep draining
						select {
						case <-qs[shardIdx]:
						default:
						}
						select {
						case qs[shardIdx] <- pkt:
						default:
							slabPool.Put(pkt[:cap(pkt)])
						}
					}
				}
			}
		}()
	}

	// progress bar loop
	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			infos := router.PollProgress()
			if len(infos) > 0 {
				// just show the first one for now
				p := infos[0]
				printProgress(p.Name, int64(p.Size), int64(p.Written), p.Start)
			}
		}
	}()

	// idle forever
	select {}
}

func printProgress(name string, total, done int64, start time.Time) {
	if total <= 0 {
		total = 1
	}
	pct := float64(done) / float64(total)
	if pct < 0 {
		pct = 0
	}
	if pct > 1 {
		pct = 1
	}
	elapsed := time.Since(start).Seconds()
	mbps := 0.0
	if elapsed > 0 {
		mbps = (8 * float64(done) / 1e6) / elapsed
	}
	var eta string
	if mbps > 0 {
		bitsRemaining := 8 * float64(total-done)
		sec := bitsRemaining / (mbps * 1e6)
		eta = durShort(time.Duration(sec * float64(time.Second)))
	} else {
		eta = "--"
	}
	const barW = 30
	filled := int(pct * barW)
	if filled > barW {
		filled = barW
	}
	bar := bytes.Repeat([]byte("="), filled)
	rest := bytes.Repeat([]byte(" "), barW-filled)
	fmt.Printf("\r[%-s%s] %6.2f%%  %6.1f Mb/s  ETA %s  %s",
		bar, rest, pct*100, mbps, eta, name)
}

func durShort(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	hrs := int(d.Hours())
	min := int(d.Minutes()) % 60
	sec := int(d.Seconds()) % 60
	if hrs > 0 {
		return fmt.Sprintf("%dh%02dm", hrs, min)
	}
	if min > 0 {
		return fmt.Sprintf("%dm%02ds", min, sec)
	}
	return fmt.Sprintf("%ds", sec)
}
