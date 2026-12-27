package storage

import "encoding/binary"

// PEResourceRegion locates the .rsrc section inside a Windows PE executable (.exe/.dll)
// from its first header bytes so icon resources can be prefetched for fast Explorer rendering.
type PEResourceRegion struct {
	Offset int64
	Size   int64
}

func ParsePEResourceRegion(buf []byte) *PEResourceRegion {
	if len(buf) < 64 || binary.LittleEndian.Uint16(buf[0:2]) != 0x5A4D {
		return nil
	}
	pe := int(binary.LittleEndian.Uint32(buf[0x3C:0x40]))
	if pe < 0 || pe+24 > len(buf) || binary.LittleEndian.Uint32(buf[pe:pe+4]) != 0x4550 {
		return nil
	}
	nSec := int(binary.LittleEndian.Uint16(buf[pe+6 : pe+8]))
	optSize := int(binary.LittleEndian.Uint16(buf[pe+20 : pe+22]))
	opt := pe + 24
	if opt+2 > len(buf) {
		return nil
	}
	magic := binary.LittleEndian.Uint16(buf[opt : opt+2])
	dirs := opt + 96
	if magic == 0x20B { // PE32+
		dirs = opt + 112
	}
	if dirs+24 > len(buf) {
		return nil
	}
	rva := binary.LittleEndian.Uint32(buf[dirs+16 : dirs+20])
	size := binary.LittleEndian.Uint32(buf[dirs+20 : dirs+24])
	if rva == 0 || size == 0 {
		return nil
	}
	sec := opt + optSize
	for i := 0; i < nSec && sec+40 <= len(buf); i, sec = i+1, sec+40 {
		va := binary.LittleEndian.Uint32(buf[sec+12 : sec+16])
		vsize := binary.LittleEndian.Uint32(buf[sec+8 : sec+12])
		rawSize := binary.LittleEndian.Uint32(buf[sec+16 : sec+20])
		if rawSize > vsize {
			vsize = rawSize
		}
		if rva >= va && rva < va+vsize {
			rawPtr := binary.LittleEndian.Uint32(buf[sec+20 : sec+24])
			return &PEResourceRegion{
				Offset: int64(rva-va) + int64(rawPtr),
				Size:   int64(size),
			}
		}
	}
	return nil
}
