package rtfdocx

import (
	"encoding/binary"
	"testing"
)

func TestPictureHeaders(t *testing.T) {
	head := placeable(100, 90000)
	if len(head) != 22 || binary.LittleEndian.Uint32(head) != 0x9AC6CDD7 {
		t.Fatalf("%x", head)
	}
	sum := uint16(0)
	for i := 0; i < 22; i += 2 {
		sum ^= binary.LittleEndian.Uint16(head[i:])
	}
	if sum != 0 {
		t.Error("wrong checksum")
	}
	dib := make([]byte, 48)
	binary.LittleEndian.PutUint32(dib, 40)
	binary.LittleEndian.PutUint16(dib[14:], 8)
	if got := bitmap(dib); string(got[:2]) != "BM" || binary.LittleEndian.Uint32(got[10:]) != 14+40+4*256 {
		t.Errorf("%x", got[:14])
	}
	binary.LittleEndian.PutUint16(dib[14:], 32)
	binary.LittleEndian.PutUint32(dib[16:], 3)
	if got := bitmap(dib); binary.LittleEndian.Uint32(got[10:]) != 14+40+4*3 {
		t.Errorf("%x", got[:14])
	}
	binary.LittleEndian.PutUint32(dib[32:], 9999)
	if bitmap(dib) != nil || bitmap(dib[:20]) != nil {
		t.Error("a bad bitmap was taken")
	}
}
