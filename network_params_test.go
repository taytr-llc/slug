//go:build slugphasea

// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"testing"

	"github.com/taytr-llc/slug/chaincfg/v2"
	"github.com/taytr-llc/slug/wire/v2"
)

// TestProductionNetworkIsNotDefault checks the test-only slugphasea fixture
// profile, the pre-cutover default: slugd's main network is the Phase-A
// chain and --slugprod is a separate selection with its own ports and data
// directory (docs/design/PRODUCTION_GENESIS.md).
func TestProductionNetworkIsNotDefault(t *testing.T) {
	if activeNetParams != &mainNetParams || mainNetParams.Params != &chaincfg.MainNetParams ||
		mainNetParams.Net != wire.PhaseANet || mainNetParams.rpcPort != "29332" || mainNetParams.DefaultPort != "29333" || netName(&mainNetParams) != "mainnet" {
		t.Fatal("the default network is not the unchanged Phase-A chain")
	}
	if productionNetParams.Params != &chaincfg.ProductionNetParams || productionNetParams.Net != wire.ProductionNet ||
		productionNetParams.rpcPort != "29432" || productionNetParams.DefaultPort != "29433" || netName(&productionNetParams) != "slugprod" {
		t.Fatal("--slugprod does not select the separate production network")
	}
	c := config{SLUGProd: true, DisableDNSSeed: true, ConnectPeers: []string{"127.0.0.1:1"}, RPCUser: "u", RPCPass: "p",
		RPCListeners: []string{"127.0.0.1:2"}, Listeners: []string{"127.0.0.1:3"}, LocalWalletPilot: true}
	if validateLocalWalletPilot(&c, productionNetParams.Params) == nil {
		t.Fatal("the Phase-A local wallet pilot exception accepted the production network")
	}
	c.SLUGProd = false
	if e := validateLocalWalletPilot(&c, mainNetParams.Params); e != nil {
		t.Fatal("the Phase-A local wallet pilot exception changed", e)
	}
}
