// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package blockchain

import (
	"crypto/ed25519"
	"crypto/sha256"
	"testing"

	"github.com/taytr-llc/slug/blockchain/internal/testhelper"
	"github.com/taytr-llc/slug/btcutil/v2"
	"github.com/taytr-llc/slug/chaincfg/v2"
	"github.com/taytr-llc/slug/chainhash/v2"
)

func finalityTestChain(t *testing.T, name string) (*BlockChain, *chaincfg.Params, ed25519.PrivateKey, func()) {
	t.Helper()
	chain, _, tearDown := utxoCacheTestChain(name)
	seed := sha256.Sum256([]byte("finality test key"))
	key := ed25519.NewKeyFromSeed(seed[:])
	chain.chainParams.FinalityPublicKey = key.Public().(ed25519.PublicKey)
	return chain, chain.chainParams, key, tearDown
}

func sign(t *testing.T, params *chaincfg.Params, key ed25519.PrivateKey, h int32, hash chainhash.Hash) chaincfg.FinalityCheckpoint {
	t.Helper()
	c, err := chaincfg.SignFinality(params, key, h, hash)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func genesisTip(params *chaincfg.Params) *btcutil.Block {
	tip := btcutil.NewBlock(params.GenesisBlock)
	tip.SetHeight(0)
	return tip
}

// A longer chain forking below the finalized block never becomes the best
// chain; the finalized chain keeps extending.
func TestFinalityRefusesDeepReorg(t *testing.T) {
	chain, params, key, tearDown := finalityTestChain(t, "TestFinalityRefusesDeepReorg")
	defer tearDown()
	main, spends, err := addBlocks(10, chain, genesisTip(params), []*testhelper.SpendableOut{})
	if err != nil {
		t.Fatal(err)
	}
	ok, err := chain.ApplyFinality(sign(t, params, key, 8, *main[7]))
	if err != nil || !ok {
		t.Fatalf("apply: %v %v", ok, err)
	}
	st := chain.FinalityState()
	if !st.Known || st.Confirmations != 3 || st.BestHeight != 10 {
		t.Fatalf("state %+v", st)
	}
	b5, _ := chain.BlockByHeight(5)
	if _, _, err := addBlocks(8, chain, b5, spends[4]); err != nil {
		t.Fatal(err)
	}
	best := chain.BestSnapshot()
	if best.Height != 10 || best.Hash != *main[9] {
		t.Fatalf("attacker chain won: tip %d %v", best.Height, best.Hash)
	}
	tip, _ := chain.BlockByHeight(10)
	if _, _, err := addBlocks(1, chain, tip, spends[9]); err != nil {
		t.Fatal(err)
	}
	if chain.BestSnapshot().Height != 11 {
		t.Fatal("finalized chain did not extend")
	}

	// A reorg above the finalized block is still ordinary proof of work.
	b9, _ := chain.BlockByHeight(9)
	if _, _, err := addBlocks(4, chain, b9, spends[8]); err != nil {
		t.Fatal(err)
	}
	if h := chain.BestSnapshot().Height; h != 13 {
		t.Fatalf("shallow reorg refused: tip %d", h)
	}
}

// Learning a checkpoint on a side chain moves the best chain onto it.
func TestFinalityMovesToSignedChain(t *testing.T) {
	chain, params, key, tearDown := finalityTestChain(t, "TestFinalityMovesToSignedChain")
	defer tearDown()
	_, spends, err := addBlocks(10, chain, genesisTip(params), []*testhelper.SpendableOut{})
	if err != nil {
		t.Fatal(err)
	}
	b5, _ := chain.BlockByHeight(5)
	side, _, err := addBlocks(3, chain, b5, spends[4])
	if err != nil {
		t.Fatal(err)
	}
	if chain.BestSnapshot().Height != 10 {
		t.Fatal("setup: side chain should be shorter")
	}
	if ok, err := chain.ApplyFinality(sign(t, params, key, 7, *side[1])); err != nil || !ok {
		t.Fatalf("apply: %v %v", ok, err)
	}
	best := chain.BestSnapshot()
	if best.Height != 8 || best.Hash != *side[2] {
		t.Fatalf("tip %d %v, want side tip 8", best.Height, best.Hash)
	}
}

// An unknown finalized block rewinds the best chain below its height.
func TestFinalityUnknownBlockRewinds(t *testing.T) {
	chain, params, key, tearDown := finalityTestChain(t, "TestFinalityUnknownBlockRewinds")
	defer tearDown()
	if _, _, err := addBlocks(10, chain, genesisTip(params), []*testhelper.SpendableOut{}); err != nil {
		t.Fatal(err)
	}
	if ok, err := chain.ApplyFinality(sign(t, params, key, 8, chainhash.Hash{1})); err != nil || !ok {
		t.Fatalf("apply: %v %v", ok, err)
	}
	if h := chain.BestSnapshot().Height; h != 7 {
		t.Fatalf("tip %d, want 7", h)
	}
	if st := chain.FinalityState(); st.Confirmations != 0 {
		t.Fatalf("state %+v", st)
	}
}

func TestFinalityRejectsBadAndOld(t *testing.T) {
	chain, params, key, tearDown := finalityTestChain(t, "TestFinalityRejectsBadAndOld")
	defer tearDown()
	main, _, err := addBlocks(6, chain, genesisTip(params), []*testhelper.SpendableOut{})
	if err != nil {
		t.Fatal(err)
	}
	c := sign(t, params, key, 4, *main[3])
	bad := c
	bad.Signature = append([]byte(nil), c.Signature...)
	bad.Signature[0] ^= 1
	if _, err := chain.ApplyFinality(bad); err == nil {
		t.Fatal("bad signature accepted")
	}
	seed := sha256.Sum256([]byte("someone else"))
	if _, err := chain.ApplyFinality(sign(t, params, ed25519.NewKeyFromSeed(seed[:]), 4, *main[3])); err == nil {
		t.Fatal("foreign key accepted")
	}
	if ok, err := chain.ApplyFinality(c); !ok || err != nil {
		t.Fatalf("apply: %v %v", ok, err)
	}
	if ok, err := chain.ApplyFinality(sign(t, params, key, 3, *main[2])); ok || err != nil {
		t.Fatalf("older adopted: %v %v", ok, err)
	}
	if ok, err := chain.ApplyFinality(sign(t, params, key, 4, chainhash.Hash{2})); ok || err != nil {
		t.Fatalf("equivocation adopted: %v %v", ok, err)
	}
	if f, _ := chain.Finality(); f.Hash != *main[3] {
		t.Fatal("finality changed")
	}
	noKey := *params
	noKey.FinalityPublicKey = nil
	if err := c.Verify(&noKey); err != chaincfg.ErrNoFinalityAuthority {
		t.Fatalf("no-key verify: %v", err)
	}
}
