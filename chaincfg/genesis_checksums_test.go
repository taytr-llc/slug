// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package chaincfg

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestProductionGenesisChecksums checks the frozen production-genesis set
// (both vectors and the independent oracle) against its SHA256SUMS, so a
// vector or oracle cannot change without the recorded checksums changing in
// the same commit (shasum -a 256 -c SHA256SUMS).
func TestProductionGenesisChecksums(t *testing.T) {
	dir := filepath.Join("testdata", "production-genesis")
	raw, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		sum, name, ok := strings.Cut(line, "  ")
		if !ok || len(sum) != 64 {
			t.Fatalf("malformed SHA256SUMS line %q", line)
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := sha256.Sum256(data); hex.EncodeToString(got[:]) != sum {
			t.Errorf("%s: sha256 %x, SHA256SUMS records %s", name, got, sum)
		}
		names = append(names, name)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, e := range entries {
		if e.Name() != "SHA256SUMS" {
			files = append(files, e.Name())
		}
	}
	sort.Strings(names)
	sort.Strings(files)
	if strings.Join(names, ",") != strings.Join(files, ",") {
		t.Fatalf("SHA256SUMS covers %v, directory holds %v", names, files)
	}
}
