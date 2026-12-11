//go:build !slugphasea

// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taytr-llc/slug/chaincfg/v2"
	"github.com/taytr-llc/slug/wire/v2"
)

// TestMainNetworkIsProduction checks the genesis cutover
// (docs/design/PRODUCTION_GENESIS.md section 6): slugd's default network is
// the production network under the name "mainnet" (data directory mainnet,
// ports 29433/29432, the public seed), and the local wallet pilot exception
// follows it.
func TestMainNetworkIsProduction(t *testing.T) {
	if activeNetParams != &mainNetParams || mainNetParams.Params != &chaincfg.MainNetParams ||
		mainNetParams.Net != wire.ProductionNet || wire.MainNet != wire.ProductionNet || mainNetParams.rpcPort != "29432" ||
		mainNetParams.DefaultPort != "29433" || netName(&mainNetParams) != "mainnet" ||
		*mainNetParams.GenesisHash != *chaincfg.ProductionNetParams.GenesisHash {
		t.Fatal("the default network is not the production network")
	}
	if !wire.TestPoW && mainNetParams.GenesisHash.String() != chaincfg.ProductionGenesisHashHex {
		t.Fatal("the compiled genesis is not the generated production genesis")
	}
	if len(mainNetParams.DNSSeeds) != 1 || mainNetParams.DNSSeeds[0].Host != "node.slugnight.com" {
		t.Fatal("the production DNS seed is not node.slugnight.com")
	}
	c := config{DisableDNSSeed: true, ConnectPeers: []string{"127.0.0.1:1"}, RPCUser: "u", RPCPass: "p",
		RPCListeners: []string{"127.0.0.1:2"}, Listeners: []string{"127.0.0.1:3"}, LocalWalletPilot: true}
	if e := validateLocalWalletPilot(&c, mainNetParams.Params); e != nil {
		t.Fatal("the local wallet pilot refused the production main network", e)
	}
	if validateLocalWalletPilot(&c, &chaincfg.PhaseANetParams) == nil {
		t.Fatal("the local wallet pilot accepted the retired Phase-A chain")
	}
}

// TestSLUGProdRetired checks that --slugprod, a separate production network
// before the cutover, is refused now that the production network is the main
// network.
func TestSLUGProdRetired(t *testing.T) {
	saved := activeNetParams
	defer func() { activeNetParams = saved }()
	savedArgs := os.Args
	defer func() { os.Args = savedArgs }()
	os.Args = []string{"slugd", "--slugprod", "--datadir=" + t.TempDir(), "--configfile=" + filepath.Join(t.TempDir(), "none.conf")}
	if _, _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), "--slugprod is retired") {
		t.Fatalf("--slugprod was not refused: %v", err)
	}
}
