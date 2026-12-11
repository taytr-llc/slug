//go:build slugphasea

// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package wire

// MainNet is the retired Phase-A test chain's magic in the test-only
// slugphasea fixture profile. That profile is exactly the pre-cutover default
// build: it keeps the historical Phase-A fixtures and their tests (signed
// Phase-A checkpoints, pins, pool and wallet vectors) runnable after the
// genesis cutover. Never ship it: release builds refuse the tag.
const MainNet = PhaseANet

// ProductionNetProfile reports whether this build's MainNet is the production
// network: false only in this test-only slugphasea profile.
const ProductionNetProfile = false

func init() {
	bnStrings[ProductionNet] = "ProductionNet"
}
