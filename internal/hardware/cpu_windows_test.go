package hardware

import (
	"encoding/binary"
	"testing"
)

func TestCPUGroupLayout(t *testing.T) {
	data := make([]byte, 32+2*48)
	binary.LittleEndian.PutUint32(data, 4)
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)))
	binary.LittleEndian.PutUint16(data[10:], 2)
	data[33], data[81] = 64, 32
	binary.LittleEndian.PutUint64(data[72:], ^uint64(0))
	binary.LittleEndian.PutUint64(data[120:], 0xaaaaaaaaaaaaaaaa)
	if n := LogicalCount(decodeGroups(data)); n != 96 {
		t.Fatalf("expected 96 CPUs across 2 groups, got %d", n)
	}
	if decodeGroups(data[:80]) != nil {
		t.Fatal("truncated group record accepted")
	}
}
