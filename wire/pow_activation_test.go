// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package wire

import (
	"bytes"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"
)

// D50 amended (November 23, 2026): the memory cost switches by the header's
// own timestamp at 2026-11-24T06:00:00Z; earlier headers keep their digests.
func TestPoWMemoryActivationByHeaderTimestamp(t *testing.T) {
	if powMemoryActivationUnix != 1795500000 {
		t.Fatal("activation time changed")
	}
	saved := blockHeaderHashes
	t.Cleanup(func() { blockHeaderHashes = saved })
	blockHeaderHashes = newBlockHeaderHashCache(0)
	for _, c := range []struct {
		unix   int64
		memory uint32
	}{
		{powMemoryActivationUnix - 1, powArgon2Memory},
		{powMemoryActivationUnix, powArgon2MemoryV2},
		{powMemoryActivationUnix + 86400, powArgon2MemoryV2},
		{1763251200, powArgon2Memory}, // Phase A era
	} {
		h := BlockHeader{Version: 1, Timestamp: time.Unix(c.unix, 0), Bits: 0x1d00ffff, Nonce: 42}
		var buf bytes.Buffer
		if err := writeBlockHeader(&buf, 0, &h); err != nil {
			t.Fatal(err)
		}
		want := argon2.IDKey(buf.Bytes(), buf.Bytes(), 1, c.memory, 1, 32)
		got := h.BlockHash()
		if !bytes.Equal(got[:], want) {
			t.Fatalf("timestamp %d: digest does not use %d KiB", c.unix, c.memory)
		}
	}
	if !TestPoW && powArgon2MemoryV2 != 128*1024 {
		t.Fatal("production memory after activation is not 128 MiB")
	}
}
