// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package wire

import (
	"sync"
	"testing"
	"time"

	"github.com/taytr-llc/slug/chainhash/v2"
)

// EF-39: a selected bound serializes proof-of-work hashes without changing
// any digest.
func TestPoWHashConcurrencyBoundKeepsDigests(t *testing.T) {
	headers := make([]BlockHeader, 3)
	for i := range headers {
		headers[i] = BlockHeader{Version: 1, Timestamp: time.Unix(1700000000+int64(i), 0), Bits: 0x207fffff, Nonce: uint32(9000 + i)}
	}
	want := make([]chainhash.Hash, len(headers))
	saved := blockHeaderHashes
	t.Cleanup(func() { blockHeaderHashes = saved; SetPoWHashConcurrency(0) })
	blockHeaderHashes = newBlockHeaderHashCache(0) // no memo: every call hashes
	for i := range headers {
		want[i] = headers[i].BlockHash()
	}
	SetPoWHashConcurrency(1)
	powHashPeak.Store(0)
	var wg sync.WaitGroup
	got := make([]chainhash.Hash, len(headers))
	for i := range headers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			got[i] = headers[i].BlockHash()
		}(i)
	}
	wg.Wait()
	if peak := powHashPeak.Load(); peak != 1 {
		t.Fatal("bounded hashes overlapped", peak)
	}
	for i := range headers {
		if got[i] != want[i] {
			t.Fatal("digest changed under the bound", i)
		}
	}
}
