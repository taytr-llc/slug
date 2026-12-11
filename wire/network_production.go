//go:build !slugphasea

// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package wire

// MainNet represents the main SLUG network of this build: the production
// network (docs/design/PRODUCTION_GENESIS.md). The genesis cutover redefined
// it in place, as change set 2 did for Bitcoin -> SLUG, exactly as the former
// slugproductionnet rehearsal profile did. The retired Phase-A test chain
// keeps its magic as PhaseANet; it is MainNet only in the test-only
// slugphasea fixture profile (network_phasea.go).
const MainNet = ProductionNet

// ProductionNetProfile reports whether this build's MainNet is the production
// network: true in every build except the test-only slugphasea profile.
const ProductionNetProfile = true

func init() {
	bnStrings[PhaseANet] = "PhaseANet"
}
