// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package blockchain

import (
	"container/list"
	"fmt"

	"github.com/taytr-llc/slug/chaincfg/v2"
)

// Finality enforcement (chaincfg/finality.go). Once a node holds a verified
// finality checkpoint F, the best chain must contain F: a block at or above
// F's height is only accepted as (part of) the best chain if its ancestor at
// F's height is F, and a chain below F's height only if it leads to F (when
// F's block is known). Blocks that fail this are kept as a side chain, never
// marked invalid and never cause a ban: a node that has not yet heard of F
// would accept them, so they are not a protocol violation.

// finalityAllows reports whether node may be (part of) the best chain.
// The caller holds chainLock.
func (b *BlockChain) finalityAllows(node *blockNode) bool {
	f := b.finality
	if f == nil || node == nil {
		return true
	}
	if node.height >= f.Height {
		a := node.Ancestor(f.Height)
		return a != nil && a.hash == f.Hash
	}
	// Below F: when F's block is known, only its own ancestors (so a
	// best chain holding F is never abandoned); otherwise anything, as
	// the node cannot yet tell which chain leads to F.
	if fn := b.index.LookupNode(&f.Hash); fn != nil {
		a := fn.Ancestor(node.height)
		return a != nil && a.hash == node.hash
	}
	return true
}

// logFinalityRefusal logs a refused block. Only a chain with more work than
// the best chain (one that proof of work alone would have switched to, the
// shape of a double-spend attempt) is a warning (finality_refused) that
// monitoring can alert on; a late stale block is only debug output.
func (b *BlockChain) logFinalityRefusal(node *blockNode) {
	f := b.finality
	fork := b.bestChain.FindFork(node)
	forkHeight := int32(-1)
	if fork != nil {
		forkHeight = fork.height
	}
	logf := log.Debugf
	if node.workSum.Cmp(b.bestChain.Tip().workSum) > 0 {
		logf = log.Warnf
	}
	logf("FINALITY: refused chain at block %v (height %d) forking at height %d below finalized height %d (%v)",
		node.hash, node.height, forkHeight, f.Height, f.Hash)
}

// Finality returns the latest verified finality checkpoint, if any.
//
// This function is safe for concurrent access.
func (b *BlockChain) Finality() (chaincfg.FinalityCheckpoint, bool) {
	b.chainLock.RLock()
	defer b.chainLock.RUnlock()
	if b.finality == nil {
		return chaincfg.FinalityCheckpoint{}, false
	}
	c := *b.finality
	c.Signature = append([]byte(nil), c.Signature...)
	return c, true
}

// FinalityState is Finality with its relation to the best chain.
type FinalityState struct {
	Checkpoint chaincfg.FinalityCheckpoint
	Known      bool  // a checkpoint has been verified
	BestHeight int32 // best chain height
	// Confirmations of the finalized block on the best chain (the tip
	// counts as one); zero when the checkpoint is above the tip or the
	// best chain does not contain it.
	Confirmations int32
}

// FinalityState returns a coherent snapshot of finality and the best chain.
func (b *BlockChain) FinalityState() FinalityState {
	b.chainLock.RLock()
	defer b.chainLock.RUnlock()
	tip := b.bestChain.Tip()
	s := FinalityState{BestHeight: tip.height}
	if b.finality == nil {
		return s
	}
	s.Known = true
	s.Checkpoint = *b.finality
	s.Checkpoint.Signature = append([]byte(nil), b.finality.Signature...)
	if n := b.bestChain.NodeByHeight(b.finality.Height); n != nil && n.hash == b.finality.Hash {
		s.Confirmations = tip.height - n.height + 1
	}
	return s
}

// ApplyFinality verifies c against the network's finality key and, if it is
// newer than the one held, adopts it and moves the best chain onto it when
// needed. It reports whether c was adopted (callers relay adopted ones).
// An equal or older checkpoint is ignored without error.
//
// This function is safe for concurrent access.
func (b *BlockChain) ApplyFinality(c chaincfg.FinalityCheckpoint) (bool, error) {
	if err := c.Verify(b.chainParams); err != nil {
		return false, err
	}
	b.chainLock.Lock()
	defer b.chainLock.Unlock()
	if f := b.finality; f != nil && c.Height <= f.Height {
		if c.Height == f.Height && c.Hash != f.Hash {
			log.Warnf("FINALITY: signer equivocated at height %d (%v kept, %v ignored)", f.Height, f.Hash, c.Hash)
		}
		return false, nil
	}
	c.Signature = append([]byte(nil), c.Signature...)
	b.finality = &c
	if err := b.enforceFinality(); err != nil {
		log.Errorf("FINALITY: moving to checkpoint height %d (%v): %v", c.Height, c.Hash, err)
	}
	return true, nil
}

// enforceFinality moves a best chain that does not hold the finality
// checkpoint onto the most-work known chain that does, or back below the
// checkpoint's height when no such chain is known yet (the node then syncs
// the finalized chain from its peers). The caller holds chainLock.
func (b *BlockChain) enforceFinality() error {
	tip := b.bestChain.Tip()
	if b.finalityAllows(tip) {
		return nil
	}
	var best *blockNode
	for _, t := range b.index.InactiveTips(b.bestChain) {
		if t.status.KnownInvalid() {
			continue
		}
		// Walk down to the highest ancestor finality allows.
		n := t
		for n != nil && !b.finalityAllows(n) {
			n = n.parent
		}
		if n == nil || !b.index.NodeStatus(n).HaveData() {
			continue
		}
		if best == nil || n.workSum.Cmp(best.workSum) > 0 {
			best = n
		}
	}
	// The best chain's own highest allowed ancestor.
	keep := tip
	for keep != nil && !b.finalityAllows(keep) {
		keep = keep.parent
	}
	if keep == nil {
		return fmt.Errorf("no block on the best chain is allowed")
	}
	if best == nil || best.workSum.Cmp(keep.workSum) <= 0 {
		best = keep
	}
	f := b.finality
	log.Warnf("FINALITY: best chain %v (height %d) conflicts with finalized height %d (%v); moving to %v (height %d)",
		tip.hash, tip.height, f.Height, f.Hash, best.hash, best.height)
	var detach, attach *list.List
	if b.bestChain.Contains(best) {
		detach, attach = list.New(), list.New()
		for n := tip; n != nil && n != best; n = n.parent {
			detach.PushBack(n)
		}
	} else {
		detach, attach = b.getReorganizeNodes(best)
	}
	err := b.reorganizeChain(detach, attach)
	if writeErr := b.index.flushToDB(); writeErr != nil {
		log.Warnf("Error flushing block index changes to disk: %v", writeErr)
	}
	return err
}
