//go:build slugphasea

// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package chaincfg

// The test-only slugphasea fixture profile is exactly the pre-cutover default
// build: MainNetParams is the retired Phase-A chain and the production network
// is a separate, explicitly selected one (slugd --slugprod). It keeps the
// historical Phase-A fixtures and their tests runnable. Never ship it.

// MainNetScriptActivationHeight is the D71 script-rule activation height of
// this build's MainNetParams: Phase A's height 62.
const MainNetScriptActivationHeight = PhaseAActivationHeight

// MainNetGenesisHashHex is this build's main-network genesis hash as a
// literal: Phase A's in this profile.
const MainNetGenesisHashHex = PhaseAGenesisHashHex

// MainNetParams is the Phase-A chain in this test-only profile.
var MainNetParams = PhaseANetParams

// registerSLUGNetworks registers the Phase-A main network and the production
// network as a separate, explicitly selected one.
func registerSLUGNetworks() {
	mustRegister(&MainNetParams)
	mustRegister(&ProductionNetParams)
}
