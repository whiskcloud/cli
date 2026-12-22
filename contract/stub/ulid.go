package stub

import (
	"encoding/binary"

	"github.com/whisk-run/contract/over"
)

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

const ulidLength = 26

func ulidText(ms uint64, entropy []byte) string {
	hi := ms<<16 | uint64(binary.BigEndian.Uint16(entropy))
	lo := binary.BigEndian.Uint64(entropy[2:])
	var places [ulidLength]struct{}
	return string(over.MapAt(places[:], func(i int, _ struct{}) byte {
		return crockford[bitsAt(hi, lo, 5*(ulidLength-1-i))&31]
	}))
}

func bitsAt(hi, lo uint64, offset int) uint64 {
	if offset >= 64 {
		return hi >> (offset - 64)
	}
	return lo>>offset | hi<<(64-offset)
}
