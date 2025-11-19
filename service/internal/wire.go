// internal/wire.go
package internal

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
)

const (
	WireMagic uint16 = 0xD1 // "diode v1"
	WireVer   uint8  = 1
	FlagMeta  uint8  = 1 << 0
)

// FrameOverhead is the fixed number of bytes added to each payload:
// frame header (struct fields) plus trailing CRC32C.
const FrameOverhead = 2 + 1 + 1 + 4 + 4 + 2 + 2 + 4 + 8 + 8 + 32 + 4

var crcTab = crc32.MakeTable(crc32.Castagnoli)

type FrameHeader struct {
	Magic       uint16 // 0xD1
	Version     uint8  // 1
	Flags       uint8  // reserved for future (e.g., last-block flag)
	StreamID    uint32 // per-file id
	BlockIdx    uint32 // RS window index (0..)
	ShardIdx    uint16 // 0..TotalShards-1
	TotalShards uint16 // N+K
	PayloadLen  uint32 // bytes of payload in this frame
	Offset      uint64 // file offset corresponding to start of this block
	FileSize    uint64 // original file size
	FileHash    [32]byte
}

// Marshal header+payload and append CRC32C
func (h *FrameHeader) Marshal(payload []byte) ([]byte, error) {
	var b bytes.Buffer
	// header
	if err := binary.Write(&b, binary.BigEndian, h.Magic); err != nil {
		return nil, err
	}
	if err := b.WriteByte(h.Version); err != nil {
		return nil, err
	}
	if err := b.WriteByte(h.Flags); err != nil {
		return nil, err
	}
	if err := binary.Write(&b, binary.BigEndian, h.StreamID); err != nil {
		return nil, err
	}
	if err := binary.Write(&b, binary.BigEndian, h.BlockIdx); err != nil {
		return nil, err
	}
	if err := binary.Write(&b, binary.BigEndian, h.ShardIdx); err != nil {
		return nil, err
	}
	if err := binary.Write(&b, binary.BigEndian, h.TotalShards); err != nil {
		return nil, err
	}
	if err := binary.Write(&b, binary.BigEndian, h.PayloadLen); err != nil {
		return nil, err
	}
	if err := binary.Write(&b, binary.BigEndian, h.Offset); err != nil {
		return nil, err
	}
	if err := binary.Write(&b, binary.BigEndian, h.FileSize); err != nil {
		return nil, err
	}
	if _, err := b.Write(h.FileHash[:]); err != nil {
		return nil, err
	}

	// payload
	if int(h.PayloadLen) != len(payload) {
		return nil, fmt.Errorf("payload len mismatch: hdr=%d got=%d", h.PayloadLen, len(payload))
	}
	b.Write(payload)

	// crc
	crc := crc32.Checksum(b.Bytes(), crcTab)
	var tail [4]byte
	binary.BigEndian.PutUint32(tail[:], crc)
	b.Write(tail[:])

	return b.Bytes(), nil
}

// Unmarshal verifies CRC and decodes header+payload.
// Returns header and a slice pointing to payload bytes of pkt (no extra allocation).
// Unmarshal verifies CRC and decodes header+payload.
// Returns header and a slice pointing to payload bytes of pkt (no extra allocation).
func Unmarshal(pkt []byte) (FrameHeader, []byte, error) {
	var h FrameHeader
	if len(pkt) < FrameOverhead {
		return h, nil, fmt.Errorf("short pkt: %d < %d", len(pkt), FrameOverhead)
	}

	// verify CRC32C
	got := crc32.Checksum(pkt[:len(pkt)-4], crcTab)
	want := binary.BigEndian.Uint32(pkt[len(pkt)-4:])
	if got != want {
		return h, nil, fmt.Errorf("crc mismatch")
	}

	// manual parsing (no reflection/binary.Read)
	// 0-2: Magic
	h.Magic = binary.BigEndian.Uint16(pkt[0:2])
	// 2: Version
	h.Version = pkt[2]
	// 3: Flags
	h.Flags = pkt[3]
	// 4-8: StreamID
	h.StreamID = binary.BigEndian.Uint32(pkt[4:8])
	// 8-12: BlockIdx
	h.BlockIdx = binary.BigEndian.Uint32(pkt[8:12])
	// 12-14: ShardIdx
	h.ShardIdx = binary.BigEndian.Uint16(pkt[12:14])
	// 14-16: TotalShards
	h.TotalShards = binary.BigEndian.Uint16(pkt[14:16])
	// 16-20: PayloadLen
	h.PayloadLen = binary.BigEndian.Uint32(pkt[16:20])
	// 20-28: Offset
	h.Offset = binary.BigEndian.Uint64(pkt[20:28])
	// 28-36: FileSize
	h.FileSize = binary.BigEndian.Uint64(pkt[28:36])
	// 36-68: FileHash
	copy(h.FileHash[:], pkt[36:68])

	if h.Magic != WireMagic || h.Version != WireVer {
		return h, nil, fmt.Errorf("bad magic/ver: %x/%d", h.Magic, h.Version)
	}

	// payload slice (exclude trailing CRC)
	// Header ends at 68 (FrameOverhead - 4 bytes CRC)
	payloadStart := 68
	payloadEnd := len(pkt) - 4
	if payloadEnd < payloadStart || payloadEnd-payloadStart != int(h.PayloadLen) {
		return h, nil, fmt.Errorf("payload len mismatch: hdr=%d got=%d", h.PayloadLen, payloadEnd-payloadStart)
	}
	return h, pkt[payloadStart:payloadEnd], nil
}
