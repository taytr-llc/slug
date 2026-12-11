// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package blockchain

import (
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/taytr-llc/slug/chaincfg/v2"
)

// The calibrated production start (EF-99, decided November 25):
// the genesis bits derive from an explicit launch hash-rate estimate, so the
// first window's blocks arrive about every 2 minutes. These tests drive the
// real retarget (calcNextRequiredDifficulty, D67's 2,016-block window and 4x
// clamp, BIP94 enabled) over synthetic header chains to show how fast the
// chain reaches steady 2-minute blocks when the real launch hash rate differs
// from the estimate (docs/evidence/production-genesis/launch-hashrate.md).

// expectedHashes is 2^256 / (target + 1), the expected Argon2id hashes per
// block at bits.
func expectedHashes(bits uint32) float64 {
	t := CompactToBig(bits)
	f, _ := new(big.Float).Quo(new(big.Float).SetInt(new(big.Int).Lsh(big.NewInt(1), 256)),
		new(big.Float).SetInt(t.Add(t, big.NewInt(1)))).Float64()
	return f
}

type launchSim struct {
	firstInterval float64 // expected seconds per block in the first window
	windows       int     // retargets before steady blocks
	blocks        int32   // blocks mined before the first steady block
	seconds       float64 // wall time until the first steady block
}

// simulateLaunch mines from the genesis bits at a constant real hash rate.
// Each block takes its expected time (deterministic) or an exponential draw
// (rng != nil). Steady means the required bits give an expected interval
// within 5% of 2 minutes at the real rate.
func simulateLaunch(t *testing.T, params *chaincfg.Params, genesisBits uint32, rate float64, rng *rand.Rand) launchSim {
	t.Helper()
	ctx := difficultyTestChainCtx{params: params}
	start := params.GenesisBlock.Header.Timestamp.Unix()
	tip := &fakeHeaderCtx{height: 0, bits: genesisBits, timestamp: start}
	clock := float64(start)
	var out launchSim
	for {
		bits, err := calcNextRequiredDifficulty(tip, time.Unix(tip.timestamp, 0), ctx)
		require.NoError(t, err)
		interval := expectedHashes(bits) / rate
		if tip.height == 0 {
			out.firstInterval = interval
		}
		if math.Abs(interval-120)/120 <= 0.05 {
			// Block tip.height+1 is the first steady block.
			out.blocks, out.seconds = tip.height, clock-float64(start)
			out.windows = int((tip.height + 1) / ctx.BlocksPerRetarget())
			return out
		}
		if rng != nil {
			interval *= rng.ExpFloat64()
		}
		clock += interval
		tip = &fakeHeaderCtx{height: tip.height + 1, bits: bits, timestamp: int64(clock), parent: tip}
		require.Less(t, tip.height, int32(20*2016), "the chain did not reach steady blocks")
	}
}

func humanDuration(s float64) string {
	switch d := time.Duration(s * float64(time.Second)); {
	case s == 0:
		return "0 (steady from block 1)"
	case d < 10*time.Second:
		return fmt.Sprintf("%.2f s", s)
	case d < 2*time.Hour:
		return fmt.Sprintf("%.1f min", d.Minutes())
	case d < 48*time.Hour:
		return fmt.Sprintf("%.1f h", d.Hours())
	default:
		return fmt.Sprintf("%.1f days", d.Hours()/24)
	}
}

// TestProductionLaunchDifficulty checks the calibrated genesis and simulates
// the launch at 0.1x to 100x of its estimate, plus the uncalibrated Phase-A
// carry-over (minimum-difficulty genesis) at the estimate.
//
//	go test -run TestProductionLaunchDifficulty -v ./blockchain
func TestProductionLaunchDifficulty(t *testing.T) {
	p := &chaincfg.ProductionNetParams
	estimate := float64(chaincfg.ProductionGenesisLaunchHashRate)
	if estimate == 0 {
		t.Skip("easy-start rehearsal genesis: uncalibrated by design")
	}
	bits := p.GenesisBlock.Header.Bits
	require.NotEqual(t, p.PowLimitBits, bits, "the production genesis is calibrated")
	// PowLimit stays 2^255-1, the floor the retarget can fall back to when
	// the estimate is high.
	limit := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(1))
	require.Equal(t, 0, limit.Cmp(p.PowLimit))
	require.Less(t, CompactToBig(bits).Cmp(CompactToBig(p.PowLimitBits)), 0)
	// At the estimate the first window runs at 2 minutes (compact
	// truncation makes it at most a hair slower).
	spacing := expectedHashes(bits) / estimate
	require.InDelta(t, 120, spacing, 0.01, "genesis bits %08x at %v H/s", bits, estimate)

	t.Logf("genesis bits %08x: %.0f expected hashes per block; launch estimate %v H/s", bits, expectedHashes(bits), estimate)
	t.Logf("| real rate | first-window block | retargets to steady | time to steady 2-min blocks | blocks (SLUG) before steady | stochastic time p50 / p90 |")
	t.Logf("| --- | --- | --- | --- | --- | --- |")
	row := func(label string, genesisBits uint32, rate float64) launchSim {
		sim := simulateLaunch(t, p, genesisBits, rate, nil)
		rng := rand.New(rand.NewSource(20261125))
		var times []float64
		for i := 0; i < 100; i++ {
			times = append(times, simulateLaunch(t, p, genesisBits, rate, rng).seconds)
		}
		sort.Float64s(times)
		t.Logf("| %s | %s | %d | %s | %d (%d) | %s / %s |", label, humanDuration(sim.firstInterval), sim.windows, humanDuration(sim.seconds),
			sim.blocks, sim.blocks*10, humanDuration(times[49]), humanDuration(times[89]))
		return sim
	}
	for _, ratio := range []float64{0.1, 0.25, 0.5, 1, 2, 4, 10, 100} {
		sim := row(fmt.Sprintf("%gx (%g H/s)", ratio, ratio*estimate), bits, ratio*estimate)
		switch {
		case ratio == 1:
			require.Zero(t, sim.blocks, "steady from block 1 at the estimate")
		case ratio >= 0.25 && ratio <= 4:
			// Within the 4x clamp one retarget reaches steady blocks.
			require.Equal(t, 1, sim.windows, "ratio %g", ratio)
			require.Equal(t, int32(2015), sim.blocks, "ratio %g", ratio)
			require.InDelta(t, 2015*120/ratio, sim.seconds, 2015*120/ratio*0.01, "ratio %g", ratio)
		default:
			require.Greater(t, sim.windows, 1, "ratio %g", ratio)
		}
	}
	unc := row(fmt.Sprintf("uncalibrated genesis %08x at 1x", p.PowLimitBits), p.PowLimitBits, estimate)
	require.Greater(t, unc.windows, 4, "the minimum-difficulty start needs many cheap windows")
}
