//go:build linux

package discovery

import (
	"context"
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestImageGoMetadataAndCache(t *testing.T) {
	image := inspectImage("/proc/self/exe")
	if image.Format != "ELF" || image.Size <= 0 || image.GoVersion == "" {
		t.Fatalf("running Go image not recognized: %+v", image)
	}
	found := false
	for _, finding := range image.Findings {
		if finding.Language == "Go" && strings.HasPrefix(finding.Confidence, "confirmed") {
			found = true
		}
	}
	if !found {
		t.Fatal("Go build metadata not identified")
	}
	if inspectImage("/proc/self/exe") != image {
		t.Fatal("unchanged image did not use immutable cache")
	}
}

func TestImageLanguageInferencesAreEvidenceBased(t *testing.T) {
	image := &ImageInfo{}
	inferImageSymbols(image, []string{"_RegisterFrame", "_RandomThing"})
	if len(image.Findings) != 0 {
		t.Fatal("ordinary symbols falsely identified Rust")
	}
	inferImageSymbols(image, []string{"__rust_alloc", "_RNvC123foo", "__gxx_personality_v0"})
	if len(image.Findings) != 2 {
		t.Fatalf("expected mixed Rust/C++ evidence: %+v", image.Findings)
	}
	for _, finding := range image.Findings {
		if finding.Confidence != "inferred component" || len(finding.Evidence) == 0 {
			t.Fatal("language evidence was presented as certainty")
		}
	}
}

func TestNativeImageDebugLanguageWithoutExecutingTarget(t *testing.T) {
	compiler, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("C compiler not installed for debug-info fixture")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "image.c")
	executable := filepath.Join(dir, "image")
	if err := os.WriteFile(source, []byte("const char *version = \"9.9.9\"; int main(void) { return 99; }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, compiler, "-std=c11", "-g", "-o", executable, source).CombinedOutput(); err != nil {
		t.Fatalf("compile fixture: %v %s", err, output)
	}
	image := inspectImage(executable)
	found := false
	for _, finding := range image.Findings {
		if finding.Language == "C" && finding.Confidence == "confirmed debug metadata" {
			found = true
		}
	}
	if !found {
		t.Fatalf("C debug language missing: %+v", image)
	}
	if image.AppVersion != "" {
		t.Fatal("arbitrary version string was incorrectly treated as app version")
	}
	script := filepath.Join(dir, "never-run")
	marker := filepath.Join(dir, "executed")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	inspectImage(script)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("image inspection executed the target")
	}
}

func TestBoundedELFLibrariesMatchTrustedImage(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	file, err := elf.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	got, err := imageLibraries(file)
	if err != nil {
		t.Fatal(err)
	}
	want, err := file.ImportedLibraries()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("libraries changed: %v != %v", got, want)
	}
}
