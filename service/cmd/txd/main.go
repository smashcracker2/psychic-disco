// txd/main.go  (SENDER) — unchanged, included for completeness
package main

import (
	"bytes"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"sender/internal"
	"sync/atomic"
	"time"
)

func main() {
	var (
		dst      = flag.String("dst", "127.0.0.1:9000", "receiver UDP addr (host:port)")
		file     = flag.String("file", "", "path to file to send")
		n        = flag.Int("n", 10, "data shards (N)")
		k        = flag.Int("k", 3, "parity shards (K)")
		shard    = flag.Int("shard", 64000, "bytes per shard")
		mbps     = flag.Int("mbps", 200, "pacing cap (approx gross Mb/s)")
		progress = flag.Bool("progress", true, "show progress bar")
	)
	flag.Parse()
	if *file == "" {
		log.Fatal("use -file to specify a file to send")
	}
	maxShard := 65507 - internal.FrameOverhead // UDP payload limit minus our header/CRC
	if *shard > maxShard {
		log.Fatalf("shard too large: %d (max %d to fit in one UDP packet)", *shard, maxShard)
	}
	total := *n + *k
	ra, err := net.ResolveUDPAddr("udp", *dst)
	if err != nil {
		log.Fatal(err)
	}
	// Use an unconnected socket so we never see ICMP port unreachable on one-way links.
	conn, err := net.ListenUDP("udp", nil)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()
	f, err := os.Open(*file)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		log.Fatal(err)
	}
	size := info.Size()
	// show progress while hashing large files before send
	hashStart := time.Now()
	var hashDone int64

	// Progress callback - called frequently during hashing
	progressCb := func(done, total int64) {
		hashDone = done
	}

	// Display goroutine - updates every 200ms
	hashing := make(chan struct{})
	go func() {
		tick := time.NewTicker(200 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				done := hashDone
				elapsed := time.Since(hashStart).Seconds()
				pct := 0.0
				if size > 0 {
					pct = float64(done) / float64(size) * 100
				}
				mbps := 0.0
				if elapsed > 0 {
					mbps = (8 * float64(done) / 1e6) / elapsed
				}
				eta := "--"
				if mbps > 0 && done < size {
					bitsRemaining := 8 * float64(size-done)
					sec := bitsRemaining / (mbps * 1e6)
					eta = durShort(time.Duration(sec * float64(time.Second)))
				}
				fmt.Printf("\rhashing %s: %6.2f%%  %6.1f MB/s  ETA %s",
					filepath.Base(info.Name()), pct, mbps/8, eta)

			case <-hashing:
				return
			}
		}
	}()

	fhash, err := internal.HashFileWithProgress(*file, progressCb)
	close(hashing)
	hashElapsed := time.Since(hashStart)
	hashMbps := 0.0
	if hashElapsed.Seconds() > 0 {
		hashMbps = (float64(size) / 1e6) / hashElapsed.Seconds()
	}
	fmt.Printf("\rhashed %s in %v (%.1f MB/s)%s\n",
		info.Name(), hashElapsed.Truncate(time.Millisecond), hashMbps, "                    ")
	if err != nil {
		log.Fatal(err)
	}
	p := internal.RSParams{DataShards: *n, ParityShards: *k, ShardSize: *shard}
	enc, err := internal.NewEncoder(p)
	if err != nil {
		log.Fatal(err)
	}
	bytesPerSecCap := (*mbps) * 1000 * 1000 / 8
	var udpBytesSent atomic.Int64
	var fileBytesDone atomic.Int64
	start := time.Now()
	var throttle func(int)
	if bytesPerSecCap > 0 {
		throttle = func(wrote int) {
			udpBytesSent.Add(int64(wrote))
			elapsed := time.Since(start)
			want := time.Duration(float64(udpBytesSent.Load()) / float64(bytesPerSecCap) * float64(time.Second))
			if want > elapsed {
				time.Sleep(want - elapsed)
			}
		}
	} else {
		throttle = func(int) {}
	}
	stopProg := make(chan struct{})
	if *progress {
		go func() {
			tick := time.NewTicker(120 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-tick.C:
					printProgress(info.Name(), size, fileBytesDone.Load(), udpBytesSent.Load(), start)
				case <-stopProg:
					printProgress(info.Name(), size, fileBytesDone.Load(), udpBytesSent.Load(), start)
					fmt.Print("\n")
					return
				}
			}
		}()
	}
	streamID := uint32(time.Now().UnixNano())
	name := filepath.Base(info.Name())
	metaPayload := []byte(name)
	metaHdr := internal.FrameHeader{
		Magic:       internal.WireMagic,
		Version:     internal.WireVer,
		Flags:       internal.FlagMeta,
		StreamID:    streamID,
		BlockIdx:    0,
		ShardIdx:    0,
		TotalShards: uint16(total),
		PayloadLen:  uint32(len(metaPayload)),
		Offset:      0,
		FileSize:    uint64(size),
		FileHash:    fhash,
	}
	metaPkt, err := metaHdr.Marshal(metaPayload)
	if err != nil {
		log.Fatalf("meta marshal: %v", err)
	}
	if _, err := conn.WriteToUDP(metaPkt, ra); err != nil {
		log.Fatalf("udp write meta: %v", err)
	}
	throttle(len(metaPkt))
	blockBytes := int64(*n * *shard)
	var off int64
	blockIdx := 0
	for off < size {
		remain := size - off
		need := blockBytes
		if remain < need {
			need = remain
		}
		block := make([]byte, need)
		if _, err := f.ReadAt(block, off); err != nil {
			log.Fatalf("read block: %v", err)
		}
		total := *n + *k
		shards := make([][]byte, total)
		for i := 0; i < *n; i++ {
			shards[i] = make([]byte, *shard)
			startOff := int64(i * *shard)
			endOff := startOff + int64(*shard)
			if startOff < need {
				if endOff > need {
					endOff = need
				}
				copy(shards[i], block[startOff:endOff])
			}
		}
		for i := *n; i < total; i++ {
			shards[i] = make([]byte, *shard)
		}
		if err := enc.Encode(shards); err != nil {
			log.Fatalf("encode: %v", err)
		}
		for sidx := 0; sidx < total; sidx++ {
			payload := shards[sidx]
			h := internal.FrameHeader{
				Magic:       internal.WireMagic,
				Version:     internal.WireVer,
				Flags:       0,
				StreamID:    streamID,
				BlockIdx:    uint32(blockIdx),
				ShardIdx:    uint16(sidx),
				TotalShards: uint16(total),
				PayloadLen:  uint32(len(payload)),
				Offset:      uint64(off),
				FileSize:    uint64(size),
				FileHash:    fhash,
			}
			pkt, err := h.Marshal(payload)
			if err != nil {
				log.Fatalf("marshal: %v", err)
			}
			if _, err := conn.WriteToUDP(pkt, ra); err != nil {
				log.Fatalf("udp write: %v", err)
			}
			throttle(len(pkt))
		}
		fileBytesDone.Add(need)
		off += need
		blockIdx++
	}
	d := time.Since(start)
	if *progress {
		close(stopProg)
	}
	avgMb := (8 * float64(udpBytesSent.Load()) / 1e6) / d.Seconds()
	fmt.Printf("tx done: file=%s size=%dB frames=%d time=%v avg=%.2f Mb/s\n",
		info.Name(), size, blockIdx*(*n+*k), d, avgMb)
}

func printProgress(name string, total, done, udpSent int64, start time.Time) {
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
		mbps = (8 * float64(udpSent) / 1e6) / elapsed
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
		bar, rest, pct*100, mbps, eta, filepath.Base(name))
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
