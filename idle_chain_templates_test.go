// Copyright (c) 2026 The SLUG developers. ISC license.

package main

import (
	"testing"

	"github.com/taytr-llc/slug/blockchain"
	"github.com/taytr-llc/slug/btcjson"
	"github.com/taytr-llc/slug/chaincfg/v2"
	"github.com/taytr-llc/slug/chainhash/v2"
	"github.com/taytr-llc/slug/peer"
)

// idleGateChain is a pilotGateChain with a checkpoint floor.
type idleGateChain struct {
	pilotGateChain
	checkpoint *chaincfg.Checkpoint
}

func (c *idleGateChain) LatestCheckpoint() *chaincfg.Checkpoint { return c.checkpoint }

// EF-175: an idle chain's templates follow peer agreement, never tip age.
func TestIdleChainTemplateReadiness(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*idleGateChain, *[]pilotTemplatePeer)
		want   bool
	}{
		{"idle-synced", func(*idleGateChain, *[]pilotTemplatePeer) {}, true},
		{"public-peer", func(_ *idleGateChain, p *[]pilotTemplatePeer) { (*p)[0].address = "192.0.2.1:29333" }, true},
		{"peer-behind", func(_ *idleGateChain, p *[]pilotTemplatePeer) { (*p)[0].height = 3 }, true},
		{"checkpoint-reached", func(c *idleGateChain, _ *[]pilotTemplatePeer) { c.checkpoint = &chaincfg.Checkpoint{Height: 61} }, true},
		{"no-peers", func(_ *idleGateChain, p *[]pilotTemplatePeer) { *p = nil }, false},
		{"handshake", func(_ *idleGateChain, p *[]pilotTemplatePeer) { (*p)[0].ready = false }, false},
		{"peer-ahead", func(_ *idleGateChain, p *[]pilotTemplatePeer) { (*p)[0].height = 62 }, false},
		{"one-of-two-ahead", func(_ *idleGateChain, p *[]pilotTemplatePeer) {
			*p = append(*p, pilotTemplatePeer{ready: true, address: "192.0.2.2:29333", height: 70})
		}, false},
		{"negative-peer-height", func(_ *idleGateChain, p *[]pilotTemplatePeer) { (*p)[0].height = -1 }, false},
		{"below-checkpoint", func(c *idleGateChain, _ *[]pilotTemplatePeer) { c.checkpoint = &chaincfg.Checkpoint{Height: 62} }, false},
		{"headers-ahead", func(c *idleGateChain, _ *[]pilotTemplatePeer) { c.height++ }, false},
		{"header-fork", func(c *idleGateChain, _ *[]pilotTemplatePeer) { c.header[0]++ }, false},
		{"tip-moved", func(c *idleGateChain, _ *[]pilotTemplatePeer) { c.after = &blockchain.BestState{Height: 62} }, false},
		{"tip-reorg", func(c *idleGateChain, _ *[]pilotTemplatePeer) {
			c.after = &blockchain.BestState{Height: 61, Hash: chainhash.Hash{2}}
		}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			chain := &idleGateChain{pilotGateChain: pilotGateChain{best: &blockchain.BestState{Height: 61, Hash: chainhash.Hash{1}}, header: chainhash.Hash{1}, height: 61}}
			peers := []pilotTemplatePeer{{address: "192.0.2.7:29333", height: 61, ready: true}}
			test.change(chain, &peers)
			if got := idleChainTemplateCurrent(chain, peers); got != test.want {
				t.Fatalf("got %v want %v", got, test.want)
			}
		})
	}
	// A chain view without a checkpoint floor fails closed.
	plain := &pilotGateChain{best: &blockchain.BestState{Height: 61, Hash: chainhash.Hash{1}}, header: chainhash.Hash{1}, height: 61}
	if idleChainTemplateCurrent(plain, []pilotTemplatePeer{{address: "192.0.2.7:29333", height: 61, ready: true}}) {
		t.Fatal("idle rule without a checkpoint floor")
	}
}

// The option is opt-in, applies only when the age heuristic refuses, and
// keeps the not-connected and unready-peer refusals.
func TestIdleChainTemplateGate(t *testing.T) {
	chain := &idleGateChain{pilotGateChain: pilotGateChain{best: &blockchain.BestState{Height: 61}}}
	conn := &pilotGateConnections{count: 1}
	sync := &pilotGateSync{}
	// Default: an idle tip refuses (the btcd age rule is unchanged).
	requireRPCErrorCode(t, checkTemplateSyncState(&config{}, chain, conn, sync), btcjson.ErrRPCClientInInitialDownload)
	idle := &config{IdleChainTemplates: true}
	// No connected peer: refused before any currentness rule.
	conn.count = 0
	requireRPCErrorCode(t, checkTemplateSyncState(idle, chain, conn, sync), btcjson.ErrRPCClientNotConnected)
	conn.count = 1
	// A connected peer whose handshake is not complete: refused.
	p, err := peer.NewOutboundPeer(&peer.Config{}, "192.0.2.7:29333")
	if err != nil {
		t.Fatal(err)
	}
	conn.peers = []rpcserverPeer{pilotGatePeer{p: p}}
	requireRPCErrorCode(t, checkTemplateSyncState(idle, chain, conn, sync), btcjson.ErrRPCClientInInitialDownload)
	// An unavailable peer entry: refused.
	conn.peers = []rpcserverPeer{pilotGatePeer{}}
	requireRPCErrorCode(t, checkTemplateSyncState(idle, chain, conn, sync), btcjson.ErrRPCClientInInitialDownload)
	// A current chain never consults peers.
	conn.peers = nil
	sync.current = true
	if err := checkTemplateSyncState(idle, chain, conn, sync); err != nil {
		t.Fatal(err)
	}
}

func TestValidateIdleChainTemplates(t *testing.T) {
	ok := config{IdleChainTemplates: true, ConnectPeers: []string{"seed.example.invalid:29333"}, DisableDNSSeed: true}
	if err := validateIdleChainTemplates(&ok); err != nil {
		t.Fatal(err)
	}
	if err := validateIdleChainTemplates(&config{}); err != nil {
		t.Fatal("off must validate", err)
	}
	for name, change := range map[string]func(*config){
		"no-connect": func(c *config) { c.ConnectPeers = nil },
		"addpeer":    func(c *config) { c.AddPeers = []string{"192.0.2.1:29333"} },
		"dns-seed":   func(c *config) { c.DisableDNSSeed = false },
		"no-rpc":     func(c *config) { c.DisableRPC = true },
		"pilot":      func(c *config) { c.LocalWalletPilot = true },
		"regtest":    func(c *config) { c.RegressionTest = true },
		"simnet":     func(c *config) { c.SimNet = true },
	} {
		c := ok
		change(&c)
		if validateIdleChainTemplates(&c) == nil {
			t.Fatal(name, "accepted")
		}
	}
}
