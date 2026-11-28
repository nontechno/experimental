//go:build linux

package discovery

import (
	"bytes"
	"compress/zlib"
	"debug/elf"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func compressedNamesELF(class elf.Class, order binary.ByteOrder, logical uint64) []byte {
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	zw.Write([]byte("\x00.shstrtab\x00"))
	zw.Close()
	headerSize, sectionSize, compressionSize := 64, 64, 24
	if class == elf.ELFCLASS32 {
		headerSize, sectionSize, compressionSize = 52, 40, 12
	}
	payload := make([]byte, compressionSize)
	order.PutUint32(payload, 1)
	if class == elf.ELFCLASS64 {
		order.PutUint64(payload[8:], logical)
		order.PutUint64(payload[16:], 1)
	} else {
		order.PutUint32(payload[4:], uint32(logical))
		order.PutUint32(payload[8:], 1)
	}
	payload = append(payload, compressed.Bytes()...)
	shoff := headerSize + len(payload)
	image := make([]byte, shoff+2*sectionSize)
	data := byte(elf.ELFDATA2LSB)
	if order == binary.BigEndian {
		data = byte(elf.ELFDATA2MSB)
	}
	copy(image, []byte{0x7f, 'E', 'L', 'F', byte(class), data, 1})
	order.PutUint16(image[16:], 2)
	order.PutUint16(image[18:], 62)
	order.PutUint32(image[20:], 1)
	if class == elf.ELFCLASS64 {
		order.PutUint64(image[40:], uint64(shoff))
		order.PutUint16(image[52:], 64)
		order.PutUint16(image[58:], 64)
		order.PutUint16(image[60:], 2)
		order.PutUint16(image[62:], 1)
	} else {
		order.PutUint32(image[32:], uint32(shoff))
		order.PutUint16(image[40:], 52)
		order.PutUint16(image[46:], 40)
		order.PutUint16(image[48:], 2)
		order.PutUint16(image[50:], 1)
	}
	copy(image[headerSize:], payload)
	section := image[shoff+sectionSize:]
	order.PutUint32(section, 1)
	order.PutUint32(section[4:], uint32(elf.SHT_STRTAB))
	if class == elf.ELFCLASS64 {
		order.PutUint64(section[8:], uint64(elf.SHF_COMPRESSED))
		order.PutUint64(section[24:], uint64(headerSize))
		order.PutUint64(section[32:], uint64(len(payload)))
		order.PutUint64(section[48:], 1)
	} else {
		order.PutUint32(section[8:], uint32(elf.SHF_COMPRESSED))
		order.PutUint32(section[16:], uint32(headerSize))
		order.PutUint32(section[20:], uint32(len(payload)))
		order.PutUint32(section[32:], 1)
	}
	return image
}
func TestELFChecksDecompressedSizesBeforeParsing(t *testing.T) {
	for _, class := range []elf.Class{elf.ELFCLASS32, elf.ELFCLASS64} {
		for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
			valid := plainNamesELF(class, order)
			if err := validateELF(bytes.NewReader(valid), int64(len(valid))); err != nil {
				t.Fatalf("valid header rejected: %v", err)
			}
			for _, size := range []uint64{16 << 20, 512 << 20} {
				malicious := compressedNamesELF(class, order, size)
				if err := validateELF(bytes.NewReader(malicious), int64(len(malicious))); err == nil {
					t.Fatalf("accepted compressed names declaring %d bytes", size)
				}
				path := filepath.Join(t.TempDir(), "image")
				if err := os.WriteFile(path, malicious, 0600); err != nil {
					t.Fatal(err)
				}
				info := inspectImage(path)
				if info.Format != "unknown" || len(info.Warnings) == 0 || !strings.Contains(info.Warnings[0], "metadata") {
					t.Fatalf("unsafe image was parsed: %+v", info)
				}
			}
		}
	}
}
func TestELFRejectsSectionTableOutsideFile(t *testing.T) {
	data := compressedNamesELF(elf.ELFCLASS64, binary.LittleEndian, 11)
	binary.LittleEndian.PutUint64(data[40:], ^uint64(0))
	if err := validateELF(bytes.NewReader(data), int64(len(data))); err == nil {
		t.Fatal("accepted overflowing section offset")
	}
}
func FuzzELFHeaders(f *testing.F) {
	f.Add(plainNamesELF(elf.ELFCLASS64, binary.LittleEndian))
	f.Add([]byte("bad ELF"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4096 {
			return
		}
		validateELF(bytes.NewReader(data), int64(len(data)))
	})
}

func plainNamesELF(class elf.Class, order binary.ByteOrder) []byte {
	data := compressedNamesELF(class, order, 11)
	headerSize, sectionSize := 64, 64
	var shoff int
	if class == elf.ELFCLASS64 {
		shoff = int(order.Uint64(data[40:]))
	} else {
		headerSize, sectionSize = 52, 40
		shoff = int(order.Uint32(data[32:]))
	}
	copy(data[headerSize:], []byte("\x00.shstrtab\x00"))
	section := data[shoff+sectionSize:]
	if class == elf.ELFCLASS64 {
		order.PutUint64(section[8:], 0)
		order.PutUint64(section[32:], 11)
	} else {
		order.PutUint32(section[8:], 0)
		order.PutUint32(section[20:], 11)
	}
	return data
}
