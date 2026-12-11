// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package chaincfg

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/taytr-llc/slug/chainhash/v2"
)

// Finality checkpoints (decided Dec 7: parts A, B and C). SLUG is CPU-mined at a
// few dozen hashes per second, so anyone renting a cloud server for an hour
// can out-mine the network and rewrite recent blocks (a double spend). A
// finality checkpoint is the operator's online signature over a block a
// few confirmations deep; nodes that know the network's FinalityPublicKey
// refuse every chain that does not contain the latest one. Proof of work
// still chooses among the blocks above it, and if the signer stops the chain
// simply runs on proof of work alone.
//
// These are distinct from the report-only SignedCheckpoint (a different
// domain and key): a SignedCheckpoint never changes chain selection.
const (
	// FinalityCheckpointVersion is the supported signing format.
	FinalityCheckpointVersion uint32 = 1

	// FinalityConfirmations is how deep the signer's block is: the tip
	// counts as one confirmation, so the signed block has two descendants.
	FinalityConfirmations int32 = 3

	finalityDomain = "SLUG finality checkpoint\x00"
)

// FinalityCheckpoint declares the block at Height with Hash final on the
// network whose parameters verify it.
type FinalityCheckpoint struct {
	Version   uint32
	Height    int32
	Hash      chainhash.Hash
	Signature []byte
}

// FinalitySigningBytes is the message the signer signs: the domain, then the
// uint32 version, uint32 network magic, 32-byte genesis hash, uint32 height
// and 32-byte block hash (little-endian integers, internal hash byte order).
func (c *FinalityCheckpoint) FinalitySigningBytes(params *Params) ([]byte, error) {
	if c == nil || params == nil || params.GenesisHash == nil {
		return nil, errors.New("finality checkpoint needs network parameters")
	}
	if c.Version != FinalityCheckpointVersion {
		return nil, fmt.Errorf("unsupported finality checkpoint version %d", c.Version)
	}
	if c.Height <= 0 || c.Hash == (chainhash.Hash{}) {
		return nil, errors.New("finality checkpoint needs a positive height and a block hash")
	}
	m := make([]byte, 0, len(finalityDomain)+4+4+32+4+32)
	m = append(m, finalityDomain...)
	m = binary.LittleEndian.AppendUint32(m, c.Version)
	m = binary.LittleEndian.AppendUint32(m, uint32(params.Net))
	m = append(m, params.GenesisHash[:]...)
	m = binary.LittleEndian.AppendUint32(m, uint32(c.Height))
	m = append(m, c.Hash[:]...)
	return m, nil
}

// SignFinality signs height/hash for params with key.
func SignFinality(params *Params, key ed25519.PrivateKey, height int32, hash chainhash.Hash) (FinalityCheckpoint, error) {
	c := FinalityCheckpoint{Version: FinalityCheckpointVersion, Height: height, Hash: hash}
	if len(key) != ed25519.PrivateKeySize {
		return FinalityCheckpoint{}, errors.New("finality key must be an Ed25519 private key")
	}
	m, err := c.FinalitySigningBytes(params)
	if err != nil {
		return FinalityCheckpoint{}, err
	}
	c.Signature = ed25519.Sign(key, m)
	return c, nil
}

// Verify checks the signature against params.FinalityPublicKey.
func (c *FinalityCheckpoint) Verify(params *Params) error {
	if params == nil || len(params.FinalityPublicKey) != ed25519.PublicKeySize {
		return ErrNoFinalityAuthority
	}
	m, err := c.FinalitySigningBytes(params)
	if err != nil {
		return err
	}
	if len(c.Signature) != ed25519.SignatureSize || !ed25519.Verify(params.FinalityPublicKey, m, c.Signature) {
		return errors.New("invalid finality checkpoint signature")
	}
	return nil
}

// ErrNoFinalityAuthority means this network has no finality key compiled in.
var ErrNoFinalityAuthority = errors.New("no finality authority is compiled for this network")

type finalityJSON struct {
	Version   uint32 `json:"version"`
	Height    int32  `json:"height"`
	Hash      string `json:"hash"`
	Signature string `json:"signature"`
}

// MarshalJSON encodes the hash in display order and the signature as hex.
func (c FinalityCheckpoint) MarshalJSON() ([]byte, error) {
	return json.Marshal(finalityJSON{c.Version, c.Height, c.Hash.String(), hex.EncodeToString(c.Signature)})
}

// UnmarshalJSON decodes the MarshalJSON form (no signature check).
func (c *FinalityCheckpoint) UnmarshalJSON(data []byte) error {
	var v finalityJSON
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if len(v.Hash) != chainhash.MaxHashStringSize || len(v.Signature) != 2*ed25519.SignatureSize {
		return errors.New("malformed finality checkpoint")
	}
	h, err := chainhash.NewHashFromStr(v.Hash)
	if err != nil {
		return err
	}
	sig, err := hex.DecodeString(v.Signature)
	if err != nil {
		return err
	}
	*c = FinalityCheckpoint{Version: v.Version, Height: v.Height, Hash: *h, Signature: sig}
	return nil
}

// RegtestFinalitySeed is the public regression-test finality signer seed:
// SHA-256 of "SLUG regtest finality key". Anyone can sign regtest finality
// checkpoints with it; it exists only for integration tests.
var RegtestFinalitySeed = func() [32]byte { return sha256.Sum256([]byte("SLUG regtest finality key")) }()

var regtestFinalityPublicKey = func() []byte {
	seed := RegtestFinalitySeed
	return ed25519.NewKeyFromSeed(seed[:]).Public().(ed25519.PublicKey)
}()
