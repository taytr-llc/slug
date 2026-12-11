// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package blockchain

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/taytr-llc/slug/chaincfg/v2"
	"github.com/taytr-llc/slug/chainhash/v2"
	"github.com/taytr-llc/slug/wire/v2"
)

// The production network's timewarp rules (docs/design/PRODUCTION_GENESIS.md
// section 2.2; decided November 25, EF-101): BIP94's boundary rule
// at heights divisible by 2,016 and BIP54's period-timespan rule at heights
// 2,015 mod 2,016. These tests build synthetic header chains (no proof-of-work
// hashing) and run the real CheckBlockHeaderContext.

// extendFake appends a header at timestamp ts to tip carrying exactly the bits
// the retarget rules require there.
func extendFake(t *testing.T, tip *fakeHeaderCtx, ts int64, ctx ChainCtx) *fakeHeaderCtx {
	t.Helper()
	bits, err := calcNextRequiredDifficulty(tip, time.Unix(ts, 0), ctx)
	require.NoError(t, err)
	return &fakeHeaderCtx{height: tip.height + 1, bits: bits, timestamp: ts, parent: tip}
}

// checkNext runs the contextual header checks for a version-4 child of tip at
// timestamp ts with the bits the retarget rules require.
func checkNext(t *testing.T, tip *fakeHeaderCtx, ts int64, ctx ChainCtx) error {
	t.Helper()
	bits, err := calcNextRequiredDifficulty(tip, time.Unix(ts, 0), ctx)
	require.NoError(t, err)
	header := &wire.BlockHeader{Version: 4, Bits: bits, Timestamp: time.Unix(ts, 0)}
	return CheckBlockHeaderContext(header, tip, BFNone, ctx, true)
}

func isTimewarp(err error) bool {
	var rule RuleError
	return errors.As(err, &rule) && rule.ErrorCode == ErrTimewarpAttack
}

func isTimeTooOld(err error) bool {
	var rule RuleError
	return errors.As(err, &rule) && rule.ErrorCode == ErrTimeTooOld
}

// boundaryChain returns heights 0..2015 at 2-minute spacing whose last block
// (2015) is timestamped two hours ahead, the most a node accepts: the setup a
// timewarp attacker uses before the first block of the next period.
func boundaryChain(t *testing.T, params *chaincfg.Params) (*fakeHeaderCtx, difficultyTestChainCtx) {
	ctx := difficultyTestChainCtx{params: params}
	start := params.GenesisBlock.Header.Timestamp.Unix()
	tip := buildFakeHeaderChain(2015, start, 120, params.GenesisBlock.Header.Bits)
	tip = extendFake(t, tip, tip.timestamp+120+7200, ctx)
	require.Equal(t, int32(2015), tip.Height())
	return tip, ctx
}

// TestProductionTimewarpBoundary checks BIP94's rule on the production
// network: the first block of a period (height 2016) may be at most 600
// seconds earlier than the previous block, and the rule applies only there.
func TestProductionTimewarpBoundary(t *testing.T) {
	p := &chaincfg.ProductionNetParams
	require.True(t, p.EnforceBIP94)
	tip, ctx := boundaryChain(t, p)
	floor := tip.timestamp - 600

	// The median time past is far below the floor, so only BIP94 binds.
	require.Less(t, CalcPastMedianTime(tip).Unix(), floor-1)
	require.NoError(t, checkNext(t, tip, floor, ctx), "exactly 600 s earlier is allowed")
	require.NoError(t, checkNext(t, tip, tip.timestamp, ctx))
	err := checkNext(t, tip, floor-1, ctx)
	require.True(t, isTimewarp(err), "601 s earlier must be a timewarp: %v", err)
	err = checkNext(t, tip, CalcPastMedianTime(tip).Unix()+1, ctx)
	require.True(t, isTimewarp(err), "back to the median time past must be a timewarp: %v", err)

	// The template floor is exactly the acceptance boundary.
	require.Equal(t, floor, TimewarpFloor(tip, ctx).Unix())

	// Inside a period the same backwards step is ordinary (MTP only).
	inside := extendFake(t, tip, floor, ctx) // height 2016
	back := CalcPastMedianTime(inside).Unix() + 1
	require.Less(t, back, inside.timestamp-600)
	require.NoError(t, checkNext(t, inside, back, ctx), "height 2017 is not a boundary")
	require.True(t, TimewarpFloor(inside, ctx).IsZero())
}

// TestProductionPeriodTimespanFloor checks BIP54's companion rule on the
// production network: the last block of a period (height 4031) may not be
// earlier than the period's first block (height 2016), even though the
// median-time-past rule alone would allow it.
func TestProductionPeriodTimespanFloor(t *testing.T) {
	p := &chaincfg.ProductionNetParams
	require.True(t, p.EnforcePeriodTimespanFloor)
	ctx := difficultyTestChainCtx{params: p}
	start := p.GenesisBlock.Header.Timestamp.Unix()
	tip := buildFakeHeaderChain(2016, start, 120, p.GenesisBlock.Header.Bits) // heights 0..2015
	// The first block of the second period is a two-hour outlier.
	tip = extendFake(t, tip, tip.timestamp+7200, ctx) // height 2016
	first := tip.timestamp
	// The rest of the period creeps forward one second per block from the
	// old tip time: always after the median time past, never reaching the
	// outlier.
	base := first - 7200
	for tip.height < 4030 {
		tip = extendFake(t, tip, base+int64(tip.height+1-2016), ctx)
	}
	require.Equal(t, int32(4030), tip.Height())
	require.Less(t, tip.timestamp, first)

	mtp := CalcPastMedianTime(tip).Unix()
	require.Less(t, mtp, first-1)
	require.NoError(t, checkNext(t, tip, first, ctx), "equal to the period's first block is allowed")
	err := checkNext(t, tip, first-1, ctx)
	require.True(t, isTimewarp(err), "earlier than the period's first block: %v", err)
	err = checkNext(t, tip, mtp+1, ctx)
	require.True(t, isTimewarp(err), "a negative period timespan: %v", err)
	require.Equal(t, first, TimewarpFloor(tip, ctx).Unix())

	// One block earlier (height 4030) is not a period end.
	prev := tip.parent
	require.NoError(t, checkNext(t, prev, CalcPastMedianTime(prev).Unix()+1, ctx))
	require.True(t, TimewarpFloor(prev, ctx).IsZero())

	// The first period ends at height 2015 and starts at genesis.
	early := buildFakeHeaderChain(2015, start, 120, p.GenesisBlock.Header.Bits) // tip 2014
	require.Equal(t, start, TimewarpFloor(early, ctx).Unix())
	require.NoError(t, checkNext(t, early, early.timestamp+120, ctx))
}

// TestTimewarpRulesOffElsewhere is the regression that no other network
// changes: the same attacker headers stay valid on the retired Phase-A chain
// (the main network until the genesis cutover), regtest and the other networks, which enforce neither
// rule, and testnet4 keeps BIP94 without the SLUG addition.
func TestTimewarpRulesOffElsewhere(t *testing.T) {
	for _, p := range []*chaincfg.Params{&chaincfg.PhaseANetParams, &chaincfg.RegressionNetParams, &chaincfg.TestNet3Params, &chaincfg.SimNetParams, &chaincfg.SigNetParams} {
		require.False(t, p.EnforceBIP94, p.Name)
		require.False(t, p.EnforcePeriodTimespanFloor, p.Name)
	}
	require.True(t, chaincfg.TestNet4Params.EnforceBIP94)
	require.False(t, chaincfg.TestNet4Params.EnforcePeriodTimespanFloor)

	p := &chaincfg.PhaseANetParams
	tip, ctx := boundaryChain(t, p)
	mtp := CalcPastMedianTime(tip).Unix()
	require.NoError(t, checkNext(t, tip, mtp+1, ctx), "Phase A has no BIP94 rule")
	require.True(t, isTimeTooOld(checkNext(t, tip, mtp, ctx)), "the median-time-past rule is unchanged")
	require.True(t, TimewarpFloor(tip, ctx).IsZero())

	// The negative-timespan period of the production test is valid here.
	start := p.GenesisBlock.Header.Timestamp.Unix()
	tip = buildFakeHeaderChain(2016, start, 120, p.GenesisBlock.Header.Bits)
	tip = extendFake(t, tip, tip.timestamp+7200, ctx)
	base := tip.timestamp - 7200
	for tip.height < 4030 {
		tip = extendFake(t, tip, base+int64(tip.height+1-2016), ctx)
	}
	require.NoError(t, checkNext(t, tip, CalcPastMedianTime(tip).Unix()+1, ctx), "Phase A has no period-timespan rule")
	require.True(t, TimewarpFloor(tip, ctx).IsZero())
}

// TestProductionRetargetUsesPeriodFirstBits checks BIP94's block-storm rule
// on the production network: the retarget scales the bits of the period's
// first block. Without ReduceMinDifficulty every block of a period carries
// the same bits, so the result equals Phase A's computation.
func TestProductionRetargetUsesPeriodFirstBits(t *testing.T) {
	prod := &chaincfg.ProductionNetParams
	require.False(t, prod.ReduceMinDifficulty)
	phaseA := *prod
	phaseA.EnforceBIP94, phaseA.EnforcePeriodTimespanFloor = false, false
	for _, spacing := range []int64{30, 120, 480} {
		tip := buildFakeHeaderChain(2016, prod.GenesisBlock.Header.Timestamp.Unix(), spacing, prod.GenesisBlock.Header.Bits)
		ts := time.Unix(tip.timestamp+spacing, 0)
		a, err := calcNextRequiredDifficulty(tip, ts, difficultyTestChainCtx{params: prod})
		require.NoError(t, err)
		b, err := calcNextRequiredDifficulty(tip, ts, difficultyTestChainCtx{params: &phaseA})
		require.NoError(t, err)
		require.Equal(t, b, a, "spacing %d", spacing)
	}
}

// TestBlockChainTimewarpFloor checks the BlockChain lookup that block
// templates use (mining.BlkTmplGenerator.MinimumTimestamp) on real block
// nodes. It hashes 2,016 headers, so it runs only under the cheap slugtestpow
// profile, as the complete chain suite does.
func TestBlockChainTimewarpFloor(t *testing.T) {
	if !wire.TestPoW {
		t.Skip("hashes 2,016 headers; run under -tags slugtestpow")
	}
	p := &chaincfg.ProductionNetParams
	chain := newFakeChain(p)
	node := chain.bestChain.Tip()
	for node.height < 2015 {
		ts := node.timestamp + 120
		if node.height == 2014 {
			ts += 7200 // a future-dated last block of the first period
		}
		node = newFakeNode(node, 4, node.bits, time.Unix(ts, 0))
		chain.index.AddNode(node)
	}
	floor, err := chain.TimewarpFloor(&node.hash)
	require.NoError(t, err)
	require.Equal(t, node.timestamp-600, floor.Unix())
	floor, err = chain.TimewarpFloor(&node.parent.hash)
	require.NoError(t, err)
	require.Equal(t, p.GenesisBlock.Header.Timestamp.Unix(), floor.Unix(), "height 2015 ends the first period")
	_, err = chain.TimewarpFloor(&chainhash.Hash{1})
	require.Error(t, err)
}
