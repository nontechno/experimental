//go:build linux

package discovery

import (
	"bytes"
	"debug/elf"
	"fmt"
	"io"
)

const maxELFNameBytes = 4 << 20
const maxELFNameLength = 4096

// Section.Open streams decompression, including legacy .zdebug encodings.
// Never use Section.Data on externally supplied metadata: it allocates using
// the declared expanded size before callers can inspect the returned bytes.
func boundedSection(section *elf.Section, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(section.Open(), limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("ELF section %s exceeds read limit", section.Name)
	}
	return data, err
}
func elfString(table []byte, offset uint64) (string, error) {
	if offset >= uint64(len(table)) {
		return "", fmt.Errorf("ELF string offset out of bounds")
	}
	end := min(uint64(len(table)), offset+maxELFNameLength+1)
	length := bytes.IndexByte(table[offset:end], 0)
	if length < 0 {
		return "", fmt.Errorf("ELF metadata string exceeds length limit or lacks terminator")
	}
	return string(table[offset : offset+uint64(length)]), nil
}

func imageSymbols(file *elf.File, image *ImageInfo) {
	total := 0
	for _, section := range file.Sections {
		if section.Type != elf.SHT_SYMTAB && section.Type != elf.SHT_DYNSYM {
			continue
		}
		if section.Size > 8<<20 || uint64(section.Link) >= uint64(len(file.Sections)) {
			image.Warnings = append(image.Warnings, "ELF symbol table exceeds limits or has an invalid link")
			continue
		}
		if file.Sections[section.Link].Type != elf.SHT_STRTAB {
			image.Warnings = append(image.Warnings, "ELF symbol table has an invalid string-table type")
			continue
		}
		table, err := boundedSection(file.Sections[section.Link], maxELFStringTable)
		if err != nil {
			image.Warnings = append(image.Warnings, err.Error())
			continue
		}
		size := 24
		if file.Class == elf.ELFCLASS32 {
			size = 16
		}
		stream := io.LimitReader(section.Open(), (8<<20)+1)
		var entry [24]byte
		consumed := 0
		for {
			n, err := io.ReadFull(stream, entry[:size])
			if err == io.EOF && n == 0 {
				break
			}
			consumed += n
			if err != nil || consumed > 8<<20 {
				image.Warnings = append(image.Warnings, "ELF symbol table is truncated or exceeds read limit")
				break
			}
			offset := file.ByteOrder.Uint32(entry[:4])
			name, err := elfString(table, uint64(offset))
			if err != nil {
				image.Warnings = append(image.Warnings, err.Error())
				break
			}
			total += len(name)
			if total > maxELFNameBytes {
				image.Warnings = append(image.Warnings, "ELF symbol-name budget exceeded; language evidence may be incomplete")
				return
			}
			inferImageSymbols(image, []string{name})
		}
	}
}

func imageLibraries(file *elf.File) ([]string, error) {
	dynamic := file.SectionByType(elf.SHT_DYNAMIC)
	if dynamic == nil {
		return nil, nil
	}
	size := 16
	if file.Class == elf.ELFCLASS32 {
		size = 8
	}
	if uint64(dynamic.Link) >= uint64(len(file.Sections)) {
		return nil, fmt.Errorf("ELF dynamic string-table link is invalid")
	}
	if file.Sections[dynamic.Link].Type != elf.SHT_STRTAB {
		return nil, fmt.Errorf("ELF dynamic string table has an invalid type")
	}
	table, err := boundedSection(file.Sections[dynamic.Link], maxELFStringTable)
	if err != nil {
		return nil, err
	}
	stream := io.LimitReader(dynamic.Open(), (8<<20)+1)
	var libraries []string
	total, consumed := 0, 0
	var entry [16]byte
	for {
		n, err := io.ReadFull(stream, entry[:size])
		if err == io.EOF && n == 0 {
			return libraries, nil
		}
		consumed += n
		if err != nil || consumed > 8<<20 {
			return libraries, fmt.Errorf("ELF dynamic table is truncated or exceeds read limit")
		}
		var tag, value uint64
		if size == 16 {
			tag = file.ByteOrder.Uint64(entry[:8])
			value = file.ByteOrder.Uint64(entry[8:])
		} else {
			tag = uint64(file.ByteOrder.Uint32(entry[:4]))
			value = uint64(file.ByteOrder.Uint32(entry[4:]))
		}
		if tag == uint64(elf.DT_NULL) {
			return libraries, nil
		}
		if tag != uint64(elf.DT_NEEDED) {
			continue
		}
		name, err := elfString(table, value)
		if err != nil {
			return libraries, err
		}
		total += len(name)
		if total > maxELFNameBytes || len(libraries) >= 4096 {
			return libraries, fmt.Errorf("ELF library-name budget exceeded")
		}
		libraries = append(libraries, name)
	}
}
