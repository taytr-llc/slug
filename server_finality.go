// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/taytr-llc/slug/blockchain"
	"github.com/taytr-llc/slug/chaincfg/v2"
	"github.com/taytr-llc/slug/peer"
	"github.com/taytr-llc/slug/wire/v2"
)

// Finality checkpoints over the network (chaincfg/finality.go). The signing
// node (--finalitykeyfile) signs the best-chain block FinalityConfirmations
// deep after every new block and sends it to its peers; every node verifies
// one against the compiled key, enforces it (blockchain/finality.go), saves
// it in finality.json beside its chain data and relays it once. A node also
// sends its latest one to each peer after the handshake. Nodes without the
// message ignore it.

const (
	finalityFileName = "finality.json"
	// The signer only signs while the tip's timestamp is this recent, so a
	// node catching up on old blocks does not sign stale history one by one.
	finalitySignMaxAge = 2 * time.Hour
	// A peer sending a checkpoint that fails verification (wrong key or
	// signature) earns this transient ban score.
	finalityBadScore = 20
)

type finalityService struct {
	s       *server
	path    string
	key     ed25519.PrivateKey // nil unless this node is the signer
	trigger chan struct{}
	mu      sync.Mutex // serializes file writes
}

// readFinalityKey reads a 64-hex-digit Ed25519 seed file.
func readFinalityKey(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	text := strings.TrimSpace(string(raw))
	seed, err := hex.DecodeString(text)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("finality key file must hold 64 hex digits")
	}
	defer clear(seed)
	return ed25519.NewKeyFromSeed(seed), nil
}

// newFinalityService loads the saved checkpoint and the signer key. A saved
// checkpoint that no longer verifies is ignored with a warning.
func newFinalityService(s *server, dataDir, keyFile string) (*finalityService, error) {
	f := &finalityService{s: s, path: filepath.Join(dataDir, finalityFileName), trigger: make(chan struct{}, 1)}
	params := s.chainParams
	enforced := len(params.FinalityPublicKey) == ed25519.PublicKeySize
	if keyFile != "" {
		key, err := readFinalityKey(cleanAndExpandPath(keyFile))
		if err != nil {
			return nil, err
		}
		pub := key.Public().(ed25519.PublicKey)
		// One parseable line: the operator copies this key into
		// chaincfg/finality_key_production.go.
		srvrLog.Infof("FINALITY: signer public_key=%x matches_network_key=%v", []byte(pub), enforced && bytes.Equal(pub, params.FinalityPublicKey))
		if enforced && bytes.Equal(pub, params.FinalityPublicKey) {
			f.key = key
		} else {
			srvrLog.Warnf("FINALITY: signer key is not this network's finality key; not signing")
		}
	}
	if !enforced {
		return f, nil
	}
	if raw, err := os.ReadFile(f.path); err == nil {
		var c chaincfg.FinalityCheckpoint
		if err := json.Unmarshal(raw, &c); err != nil {
			srvrLog.Warnf("FINALITY: ignoring unreadable %s: %v", f.path, err)
		} else if _, err := s.chain.ApplyFinality(c); err != nil {
			srvrLog.Warnf("FINALITY: ignoring saved checkpoint: %v", err)
		} else {
			srvrLog.Infof("FINALITY: loaded height=%d hash=%s", c.Height, c.Hash)
		}
	}
	if f.key != nil {
		s.chain.Subscribe(func(n *blockchain.Notification) {
			if n.Type == blockchain.NTBlockConnected {
				select {
				case f.trigger <- struct{}{}:
				default:
				}
			}
		})
	}
	return f, nil
}

func finalityMsg(c chaincfg.FinalityCheckpoint) *wire.MsgFinality {
	m := &wire.MsgFinality{Version: c.Version, Height: c.Height, Hash: c.Hash}
	copy(m.Signature[:], c.Signature)
	return m
}

func (f *finalityService) save(c chaincfg.FinalityCheckpoint) {
	raw, err := json.Marshal(c)
	if err != nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	tmp := f.path + ".next"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		srvrLog.Warnf("FINALITY: saving checkpoint: %v", err)
		return
	}
	if err := os.Rename(tmp, f.path); err != nil {
		srvrLog.Warnf("FINALITY: saving checkpoint: %v", err)
	}
}

// adopt applies c, and on adoption saves it and relays it to every peer but
// from (nil for the signer's own).
func (f *finalityService) adopt(c chaincfg.FinalityCheckpoint, from *serverPeer) (bool, error) {
	ok, err := f.s.chain.ApplyFinality(c)
	if err != nil || !ok {
		return ok, err
	}
	f.save(c)
	if from != nil {
		f.s.BroadcastMessage(finalityMsg(c), from)
	} else {
		f.s.BroadcastMessage(finalityMsg(c))
	}
	return true, nil
}

// sendTo sends the latest checkpoint to a peer that just finished its
// handshake.
func (f *finalityService) sendTo(sp *serverPeer) {
	if f == nil {
		return
	}
	if c, ok := f.s.chain.Finality(); ok {
		sp.QueueMessage(finalityMsg(c), nil)
	}
}

// OnFinality handles a peer's finality checkpoint.
func (sp *serverPeer) OnFinality(_ *peer.Peer, msg *wire.MsgFinality) {
	f := sp.server.finality
	if f == nil {
		return
	}
	c := chaincfg.FinalityCheckpoint{Version: msg.Version, Height: msg.Height, Hash: msg.Hash, Signature: append([]byte(nil), msg.Signature[:]...)}
	ok, err := f.adopt(c, sp)
	switch {
	case errors.Is(err, chaincfg.ErrNoFinalityAuthority):
	case err != nil:
		peerLog.Debugf("FINALITY: invalid checkpoint from %v: %v", sp, err)
		sp.addBanScore(0, finalityBadScore, "finality")
	case ok:
		srvrLog.Infof("FINALITY: adopted height=%d hash=%s from=%v", c.Height, c.Hash, sp)
	}
}

// signLoop signs after each new block (the signer only).
func (f *finalityService) signLoop() {
	defer f.s.wg.Done()
	if f.key == nil {
		return
	}
	for {
		select {
		case <-f.s.quit:
			return
		case <-f.trigger:
			f.signOnce(time.Now())
		}
	}
}

// signOnce signs the best-chain block FinalityConfirmations deep if it is
// newer than the held checkpoint.
func (f *finalityService) signOnce(now time.Time) {
	best := f.s.chain.BestSnapshot()
	h := best.Height - (chaincfg.FinalityConfirmations - 1)
	if h <= 0 {
		return
	}
	if c, ok := f.s.chain.Finality(); ok && h <= c.Height {
		return
	}
	tip, err := f.s.chain.HeaderByHash(&best.Hash)
	if err != nil || now.Sub(tip.Timestamp) > finalitySignMaxAge {
		return
	}
	target, err := f.s.chain.BlockHashByHeight(h)
	if err != nil {
		return
	}
	hash := *target
	c, err := chaincfg.SignFinality(f.s.chainParams, f.key, h, hash)
	if err != nil {
		srvrLog.Errorf("FINALITY: signing height %d: %v", h, err)
		return
	}
	if ok, err := f.adopt(c, nil); err != nil {
		srvrLog.Errorf("FINALITY: own checkpoint height %d: %v", h, err)
	} else if ok {
		srvrLog.Infof("FINALITY: signed height=%d hash=%s", h, hash)
	}
}
