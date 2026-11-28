//go:build linux

package discovery

import (
	"encoding/binary"
	"testing"
)

func FuzzSocketRecords(f *testing.F) {
	for _, seed := range []string{"", "0: 0100007F:1F90 00000000:0000 0A 00000002:00000003 00:0 0 1000 0 12345", "0: 2 0 00010000 0001 01 42 @socket"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, line string) {
		if len(line) > 4096 {
			return
		}
		parseInet("tcp", line, true)
		parseUnix(line, true)
		mappingFields(line)
	})
}
func FuzzImageNote(f *testing.F) {
	f.Add([]byte("GNU"))
	f.Add(make([]byte, 12))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4096 {
			return
		}
		imageNote(data, binary.LittleEndian, "GNU", 3)
		imageNote(data, binary.BigEndian, "GNU", 3)
	})
}
