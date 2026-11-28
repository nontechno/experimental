//go:build linux

package discovery

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"io"
)

const (
	maxELFSections        = 65536
	maxELFNames           = 1 << 20
	maxELFStringTable     = 16 << 20
	maxELFExpandedSection = 32 << 20
	maxELFExpandedTotal   = 64 << 20
)

// Validate raw headers before debug/elf or debug/buildinfo opens the image.
// elf.NewFile eagerly decompresses the section-name table; a ReaderAt byte
// budget cannot bound that allocation. Only the bounded section-name payload may be decompressed here.
func validateELF(r io.ReaderAt, size int64) error {
	var header [64]byte
	if _, err := r.ReadAt(header[:16], 0); err != nil {
		return fmt.Errorf("ELF header: %w", err)
	}
	if string(header[:4]) != "\x7fELF" {
		return fmt.Errorf("image is not ELF")
	}
	var order binary.ByteOrder
	switch elf.Data(header[5]) {
	case elf.ELFDATA2LSB:
		order = binary.LittleEndian
	case elf.ELFDATA2MSB:
		order = binary.BigEndian
	default:
		return fmt.Errorf("invalid ELF byte order")
	}
	var shoff uint64
	var shsize, shnum, shnames uint64
	var headerSize, sectionSize int
	switch elf.Class(header[4]) {
	case elf.ELFCLASS32:
		headerSize, sectionSize = 52, 40
	case elf.ELFCLASS64:
		headerSize, sectionSize = 64, 64
	default:
		return fmt.Errorf("invalid ELF class")
	}
	if _, err := r.ReadAt(header[:headerSize], 0); err != nil {
		return fmt.Errorf("ELF header: %w", err)
	}
	if headerSize == 64 {
		shoff = order.Uint64(header[40:])
		shsize = uint64(order.Uint16(header[58:]))
		shnum = uint64(order.Uint16(header[60:]))
		shnames = uint64(order.Uint16(header[62:]))
	} else {
		shoff = uint64(order.Uint32(header[32:]))
		shsize = uint64(order.Uint16(header[46:]))
		shnum = uint64(order.Uint16(header[48:]))
		shnames = uint64(order.Uint16(header[50:]))
	}
	if shoff == 0 {
		if shnum != 0 {
			return fmt.Errorf("ELF sections have no table")
		}
		return nil
	}
	if size < 0 || shsize < uint64(sectionSize) || shoff > uint64(size) || shsize > uint64(size)-shoff {
		return fmt.Errorf("invalid ELF section table bounds")
	}
	var section [64]byte
	if _, err := r.ReadAt(section[:sectionSize], int64(shoff)); err != nil {
		return err
	}
	if shnum == 0 {
		if headerSize == 64 {
			shnum = order.Uint64(section[32:])
		} else {
			shnum = uint64(order.Uint32(section[20:]))
		}
	}
	if shnames == uint64(elf.SHN_XINDEX) {
		if headerSize == 64 {
			shnames = uint64(order.Uint32(section[40:]))
		} else {
			shnames = uint64(order.Uint32(section[24:]))
		}
	}
	if shnum > maxELFSections || shnum > (uint64(size)-shoff)/shsize || shnames >= shnum {
		return fmt.Errorf("ELF section table exceeds metadata limits or file bounds")
	}
	// Fetch the name table through a small, explicitly bounded stream before
	// letting debug/elf eagerly copy a name for every section.
	var names []byte
	if shnames != 0 {
		if _, err := r.ReadAt(section[:sectionSize], int64(shoff+shnames*shsize)); err != nil {
			return err
		}
		if elf.SectionType(order.Uint32(section[4:])) != elf.SHT_STRTAB {
			return fmt.Errorf("invalid ELF section-name table")
		}
		var offset, length, flags uint64
		if headerSize == 64 {
			flags = order.Uint64(section[8:])
			offset = order.Uint64(section[24:])
			length = order.Uint64(section[32:])
		} else {
			flags = uint64(order.Uint32(section[8:]))
			offset = uint64(order.Uint32(section[16:]))
			length = uint64(order.Uint32(section[20:]))
		}
		if offset > uint64(size) || length > uint64(size)-offset || length > maxELFNames {
			return fmt.Errorf("ELF section names exceed metadata limit or file bounds")
		}
		if elf.SectionFlag(flags)&elf.SHF_COMPRESSED != 0 {
			return fmt.Errorf("compressed ELF section names are unsupported for bounded metadata parsing")
		}
		names = make([]byte, int(length))
		if _, err := r.ReadAt(names, int64(offset)); err != nil {
			return err
		}
	}
	totalNames := 0
	var expanded uint64
	for i := uint64(0); i < shnum; i++ {
		if _, err := r.ReadAt(section[:sectionSize], int64(shoff+i*shsize)); err != nil {
			return err
		}
		if shnames != 0 {
			offset := uint64(order.Uint32(section[:4]))
			if offset >= uint64(len(names)) {
				return fmt.Errorf("invalid ELF section-name offset")
			}
			end := min(uint64(len(names)), offset+maxELFNameLength+1)
			length := bytes.IndexByte(names[offset:end], 0)
			if length < 0 {
				return fmt.Errorf("ELF section name exceeds length limit")
			}
			totalNames += length
			if totalNames > maxELFNameBytes {
				return fmt.Errorf("ELF section-name budget exceeded")
			}
		}
		kind := elf.SectionType(order.Uint32(section[4:]))
		var flags, offset, length uint64
		if headerSize == 64 {
			flags = order.Uint64(section[8:])
			offset = order.Uint64(section[24:])
			length = order.Uint64(section[32:])
		} else {
			flags = uint64(order.Uint32(section[8:]))
			offset = uint64(order.Uint32(section[16:]))
			length = uint64(order.Uint32(section[20:]))
		}
		if kind == elf.SHT_NULL || kind == elf.SHT_NOBITS {
			continue
		}
		if offset > uint64(size) || length > uint64(size)-offset {
			return fmt.Errorf("ELF section %d exceeds file bounds", i)
		}
		logical := length
		if elf.SectionFlag(flags)&elf.SHF_COMPRESSED != 0 {
			if elf.SectionFlag(flags)&elf.SHF_ALLOC != 0 {
				return fmt.Errorf("compressed allocated ELF section %d", i)
			}
			n := 12
			if headerSize == 64 {
				n = 24
			}
			if length < uint64(n) {
				return fmt.Errorf("short ELF compression header")
			}
			var compression [24]byte
			if _, err := r.ReadAt(compression[:n], int64(offset)); err != nil {
				return err
			}
			if n == 24 {
				logical = order.Uint64(compression[8:])
			} else {
				logical = uint64(order.Uint32(compression[4:]))
			}
			if logical > maxELFExpandedSection || logical > maxELFExpandedTotal-expanded {
				return fmt.Errorf("ELF decompressed metadata exceeds limits")
			}
			expanded += logical
		}
		if i == shnames && logical > maxELFNames {
			return fmt.Errorf("ELF section names exceed metadata limit")
		}
		if kind == elf.SHT_STRTAB && logical > maxELFStringTable {
			return fmt.Errorf("ELF string table exceeds metadata limit")
		}
	}
	return nil
}
