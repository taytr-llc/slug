//go:build !slugphasea && !slugtestpow

// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package chaincfg

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/taytr-llc/slug/wire/v2"
)

// TestMainNetIsProduction checks the genesis cutover (the former
// slugproductionnet rehearsal profile): this build's main network is the
// production network, and only it.
func TestMainNetIsProduction(t *testing.T) {
	if !wire.ProductionNetProfile || wire.MainNet != wire.ProductionNet || wire.MainNet == wire.PhaseANet {
		t.Fatal("wire main network is not the production network")
	}
	want := ProductionNetParams
	want.Name = "mainnet"
	if !reflect.DeepEqual(MainNetParams, want) || MainNetParams.Net != wire.ProductionNet {
		t.Fatal("main network parameters are not the production network's")
	}
	if MainNetScriptActivationHeight != 1 || MainNetParams.GenesisHash.String() == "7893676099cf9985bb198dfb6a347d9422a19f2422cf3326a999a7230ce246cd" ||
		MainNetGenesisHashHex != ProductionGenesisHashHex || MainNetGenesisHashHex != MainNetParams.GenesisHash.String() {
		t.Fatal("Phase-A identity leaked into the production main network")
	}
	if MainNetParams.GenesisBlock.BlockHash() != *MainNetParams.GenesisHash {
		t.Fatal("production genesis hash")
	}
	// The calibrated candidate, or its easy-start twin under the test-only
	// slugproductioneasystart tag (local end-to-end mining).
	path := "testdata/production-genesis/vector.json"
	if ProductionGenesisLaunchHashRate == 0 {
		path = "testdata/production-genesis/vector-easystart.json"
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Hash string `json:"hash"`
	}
	if err = json.Unmarshal(raw, &v); err != nil || v.Hash != MainNetParams.GenesisHash.String() {
		t.Fatal("profile genesis differs from", path, err)
	}
	if !MainNetParams.EnforceBIP94 || !MainNetParams.EnforcePeriodTimespanFloor {
		t.Fatal("the production main network lacks timewarp protection")
	}
	if len(MainNetParams.DNSSeeds) != 1 || MainNetParams.DNSSeeds[0] != (DNSSeed{Host: "node.slugnight.com"}) {
		t.Fatal("the production DNS seed is not node.slugnight.com")
	}
	if err := Register(&ProductionNetParams); err != ErrDuplicateNet {
		t.Fatal("production network is not registered", err)
	}
}
