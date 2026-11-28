//go:build linux

package discovery

import (
	"bytes"
	"debug/buildinfo"
	"debug/dwarf"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"syscall"
)

var executableImages = struct {
	sync.Mutex
	entries map[string]*ImageInfo
}{entries: map[string]*ImageInfo{}}

// Only image bytes are inspected. The target program is never executed, even
// for version detection. Cached results are immutable and keyed by identity.
func inspectImage(path string) *ImageInfo {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return &ImageInfo{Format: "unavailable", Warnings: []string{err.Error()}}
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return &ImageInfo{Format: "unavailable", Warnings: []string{err.Error()}}
	}
	if !stat.Mode().IsRegular() {
		return &ImageInfo{Format: "unavailable", Warnings: []string{"executable image is not a regular file"}}
	}
	reader := &imageReader{file: file, remaining: 64 << 20}
	key := ""
	if st, ok := stat.Sys().(*syscall.Stat_t); ok {
		key = fmt.Sprintf("%d:%d:%d:%d:%d:%d", st.Dev, st.Ino, stat.Size(), stat.ModTime().UnixNano(), st.Ctim.Sec, st.Ctim.Nsec)
	}
	if key != "" {
		executableImages.Lock()
		cached := executableImages.entries[key]
		executableImages.Unlock()
		if cached != nil {
			return cached
		}
	}
	image := &ImageInfo{Format: "unknown", Size: stat.Size(), ModifiedAt: stat.ModTime(), Findings: []ImageFinding{}, BuildSettings: map[string]string{}}
	if err := validateELF(reader, stat.Size()); err != nil {
		image.Warnings = append(image.Warnings, "image metadata skipped: "+err.Error())
		return image
	}
	if info, err := buildinfo.Read(reader); err == nil {
		image.GoVersion = info.GoVersion
		image.MainModule = info.Main.Path
		if info.Main.Version != "(devel)" {
			image.AppVersion = info.Main.Version
		}
		image.Findings = append(image.Findings, ImageFinding{Language: "Go", Confidence: "confirmed build metadata", Evidence: []string{"Go build information is embedded in the executable"}})
		image.Modules = append(image.Modules, ImageModule{Path: info.Main.Path, Version: info.Main.Version, Sum: info.Main.Sum})
		for _, module := range info.Deps {
			item := ImageModule{Path: module.Path, Version: module.Version, Sum: module.Sum}
			if module.Replace != nil {
				item.Replacement = module.Replace.Path
				if module.Replace.Version != "" {
					item.Replacement += "@" + module.Replace.Version
				}
			}
			image.Modules = append(image.Modules, item)
		}
		for _, setting := range info.Settings {
			image.BuildSettings[setting.Key] = setting.Value
		}
	}
	if executable, err := elf.NewFile(reader); err == nil {
		image.Format = "ELF"
		image.Architecture = executable.Machine.String() + " / " + executable.Class.String()
		image.Type = executable.Type.String()
		for _, program := range executable.Progs {
			if program.Type == elf.PT_INTERP {
				data, _ := io.ReadAll(io.LimitReader(program.Open(), 4096))
				image.Interpreter = strings.TrimRight(string(data), "\x00")
			}
		}
		if section := executable.Section(".note.gnu.build-id"); section != nil {
			if value := imageNote(sectionBytes(section, 65536), executable.ByteOrder, "GNU", 3); len(value) > 0 {
				image.BuildID = "GNU:" + hex.EncodeToString(value)
			}
		}
		if image.BuildID == "" {
			if section := executable.Section(".note.go.buildid"); section != nil {
				if value := imageNote(sectionBytes(section, 65536), executable.ByteOrder, "Go", 4); len(value) > 0 {
					image.BuildID = "Go:" + strings.TrimRight(string(value), "\x00")
				}
			}
		}
		var importErr error
		image.Libraries, importErr = imageLibraries(executable)
		if importErr != nil {
			image.Warnings = append(image.Warnings, importErr.Error())
		}
		if section := executable.Section(".comment"); section != nil {
			for _, comment := range bytes.Split(sectionBytes(section, 65536), []byte{0}) {
				if len(comment) > 0 && len(image.Compilers) < 32 {
					image.Compilers = append(image.Compilers, string(comment))
				}
			}
		}
		imageSymbols(executable, image)
		if image.GoVersion == "" {
			if section := executable.Section(".rodata"); section != nil && bytes.Contains(sectionBytes(section, 4<<20), []byte("/rustc/")) {
				addImageFinding(image, "Rust", "inferred component", "Rust source-path marker /rustc/ in read-only data")
			}
			readDwarfLanguages(executable, image)
		}
		for _, compiler := range image.Compilers {
			if _, tail, ok := strings.Cut(compiler, "rustc version "); ok {
				fields := strings.Fields(tail)
				if len(fields) > 0 {
					image.RustVersion = fields[0]
					addImageFinding(image, "Rust", "inferred compiler marker", compiler)
				}
			}
		}
		if len(image.Findings) == 0 {
			addImageFinding(image, "Native; language undetermined", "unknown", "ELF format or GCC/Clang markers alone cannot distinguish C, C++, Rust or other native languages")
		}
	} else if len(image.Findings) == 0 {
		image.Warnings = append(image.Warnings, "image format was not recognized as ELF or a Go executable")
	}
	if reader.exhausted {
		image.Warnings = append(image.Warnings, "executable metadata read budget exceeded; image details may be incomplete")
	}
	if key != "" {
		executableImages.Lock()
		if len(executableImages.entries) >= 128 {
			executableImages.entries = map[string]*ImageInfo{}
		}
		executableImages.entries[key] = image
		executableImages.Unlock()
	}
	return image
}

func sectionBytes(section *elf.Section, limit int64) []byte {
	data, _ := io.ReadAll(io.LimitReader(section.Open(), limit))
	return data
}

func imageNote(data []byte, order binary.ByteOrder, vendor string, kind uint32) []byte {
	for len(data) >= 12 {
		nameSize, size, typ := int(order.Uint32(data)), int(order.Uint32(data[4:])), order.Uint32(data[8:])
		data = data[12:]
		nameEnd := (nameSize + 3) &^ 3
		descEnd := (size + 3) &^ 3
		if nameSize < 0 || size < 0 || nameEnd < nameSize || descEnd < size || nameEnd > len(data) || descEnd > len(data)-nameEnd {
			return nil
		}
		if strings.TrimRight(string(data[:nameSize]), "\x00") == vendor && typ == kind {
			return data[nameEnd : nameEnd+size]
		}
		data = data[nameEnd+descEnd:]
	}
	return nil
}

func addImageFinding(image *ImageInfo, language, confidence, evidence string) {
	if len(evidence) > 512 {
		evidence = evidence[:512] + "…"
	}
	for i := range image.Findings {
		if image.Findings[i].Language == language {
			if strings.HasPrefix(confidence, "confirmed") {
				image.Findings[i].Confidence = confidence
			}
			if len(image.Findings[i].Evidence) < 6 {
				image.Findings[i].Evidence = appendUnique(image.Findings[i].Evidence, evidence)
			}
			return
		}
	}
	image.Findings = append(image.Findings, ImageFinding{Language: language, Confidence: confidence, Evidence: []string{evidence}})
}

func inferImageSymbols(image *ImageInfo, symbols []string) {
	for _, name := range symbols {
		switch {
		case (len(name) > 2 && strings.HasPrefix(name, "_R") && strings.ContainsRune("NCIMXY", rune(name[2]))) || name == "rust_eh_personality" || strings.HasPrefix(name, "__rust_") || name == "rust_begin_unwind":
			addImageFinding(image, "Rust", "inferred component", "ELF symbol: "+name)
		case name == "__gxx_personality_v0" || strings.HasPrefix(name, "_ZSt") || strings.HasPrefix(name, "_ZNSt"):
			addImageFinding(image, "C++", "inferred component", "ELF symbol: "+name)
		case name == "Py_Initialize" || name == "Py_InitializeFromConfig":
			addImageFinding(image, "Python runtime", "inferred component", "ELF symbol: "+name)
		case name == "node_module_register":
			addImageFinding(image, "Node.js runtime", "inferred component", "ELF symbol: "+name)
		case name == "JLI_Launch":
			addImageFinding(image, "JVM launcher", "inferred component", "ELF symbol: "+name)
		}
	}
}

func readDwarfLanguages(executable *elf.File, image *ImageInfo) {
	var total uint64
	for _, section := range executable.Sections {
		if strings.HasPrefix(section.Name, ".zdebug_") || strings.HasPrefix(section.Name, ".debug_") && section.Flags&elf.SHF_COMPRESSED != 0 {
			image.Warnings = append(image.Warnings, "compressed DWARF skipped to bound decompression memory")
			return
		}
		if strings.HasPrefix(section.Name, ".debug_") {
			total += section.Size
			if section.Size > 16<<20 || total > 32<<20 {
				image.Warnings = append(image.Warnings, "DWARF language scan skipped: debug metadata exceeds read limit")
				return
			}
		}
	}
	data, err := executable.DWARF()
	if err != nil {
		return
	}
	reader := data.Reader()
	for count := 0; count < 256; count++ {
		entry, err := reader.Next()
		if err != nil || entry == nil {
			return
		}
		if entry.Tag != dwarf.TagCompileUnit {
			reader.SkipChildren()
			continue
		}
		language, ok := entry.Val(dwarf.AttrLanguage).(int64)
		if ok {
			name := ""
			switch language {
			case 0x1, 0x2, 0xc, 0x1d:
				name = "C"
			case 0x4, 0x19, 0x1a, 0x21, 0x2a, 0x2b:
				name = "C++"
			case 0x16:
				name = "Go"
			case 0x1c:
				name = "Rust"
			}
			if name != "" {
				addImageFinding(image, name, "confirmed debug metadata", fmt.Sprintf("DWARF compile-unit language 0x%x", language))
			}
		}
		reader.SkipChildren()
	}
}

// A cumulative read budget covers ELF/Go readers which seek through metadata.
type imageReader struct {
	file      *os.File
	remaining int64
	exhausted bool
}

func (r *imageReader) ReadAt(p []byte, off int64) (int, error) {
	if int64(len(p)) > r.remaining {
		r.exhausted = true
		return 0, fmt.Errorf("executable metadata read budget exceeded")
	}
	r.remaining -= int64(len(p))
	return r.file.ReadAt(p, off)
}
