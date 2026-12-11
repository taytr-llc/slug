// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package chaincfg

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/taytr-llc/slug/wire/v2"
)

// TestPhaseAParamsUnchanged freezes every Phase-A main network value that a
// pin, address, recovery file or peer depends on, using the literal values
// recorded in AGENTS.md "Consensus facts" rather than this package's output.
// Neither the production network nor the genesis cutover, which made it the
// main network, may move any of them: they are PhaseANetParams now.
func TestPhaseAParamsUnchanged(t *testing.T) {
	p := &PhaseANetParams
	if uint32(wire.PhaseANet) != 0x534c5547 || p.Net != wire.PhaseANet {
		t.Fatalf("Phase-A magic moved: PhaseANet %#x params %#x", uint32(wire.PhaseANet), uint32(p.Net))
	}
	if p.Name != "mainnet" || p.DefaultPort != "29333" || len(p.DNSSeeds) != 0 || len(p.Checkpoints) != 0 {
		t.Fatal("Phase-A name, port, seeds or checkpoints moved")
	}
	if PhaseAActivationHeight != 62 || PhaseAGenesisHashHex != "7893676099cf9985bb198dfb6a347d9422a19f2422cf3326a999a7230ce246cd" {
		t.Fatal("Phase-A activation height moved")
	}
	for _, h := range []int32{p.BIP0034Height, p.BIP0065Height, p.BIP0066Height} {
		if h != 62 {
			t.Fatal("Phase-A BIP34/65/66 height moved", h)
		}
	}
	for _, d := range []int{DeploymentCSV, DeploymentSegwit, DeploymentTaproot} {
		if p.Deployments[d].AlwaysActiveHeight != 62 {
			t.Fatal("Phase-A deployment height moved", d)
		}
	}
	limit := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(1))
	if p.PowLimit.Cmp(limit) != 0 || p.PowLimitBits != 0x207fffff || p.CoinbaseMaturity != 100 ||
		p.SubsidyReductionInterval != 1050000 || p.TargetTimePerBlock != 2*time.Minute ||
		p.TargetTimespan != 2016*2*time.Minute || p.RetargetAdjustmentFactor != 4 || p.ReduceMinDifficulty ||
		p.EnforceBIP94 || p.EnforcePeriodTimespanFloor || p.PoWNoRetargeting || !p.GenerateSupported || p.RuleChangeActivationThreshold != 1916 || p.MinerConfirmationWindow != 2016 {
		t.Fatal("Phase-A economics or difficulty moved")
	}
	if p.Bech32HRPSegwit != "slug" || p.PubKeyHashAddrID != 0x53 || p.ScriptHashAddrID != 0x47 || p.PrivateKeyID != 0xd3 ||
		p.WitnessPubKeyHashAddrID != 0x54 || p.WitnessScriptHashAddrID != 0x55 ||
		p.HDPrivateKeyID != [4]byte{0x73, 0x6c, 0x75, 0x67} || p.HDPublicKeyID != [4]byte{0x53, 0x4c, 0x55, 0x47} || p.HDCoinType != 0 {
		t.Fatal("Phase-A encodings moved")
	}
	if hex.EncodeToString(p.CheckpointPublicKey) != "811349556ea792060edbb0518dd3a513c5906abe495a81eaf629abd5900c44a3" {
		t.Fatal("Phase-A checkpoint key moved")
	}
	if p.GenesisHash.String() != "7893676099cf9985bb198dfb6a347d9422a19f2422cf3326a999a7230ce246cd" && !wire.TestPoW {
		t.Fatal("Phase-A genesis hash moved", p.GenesisHash)
	}
	var raw bytes.Buffer
	if err := p.GenesisBlock.Serialize(&raw); err != nil || !bytes.Equal(raw.Bytes(), genesisBlockBytes) {
		t.Fatal("Phase-A genesis bytes moved")
	}
	if p.GenesisBlock.Header.Timestamp.Unix() != 1794700800 || p.GenesisBlock.Header.Nonce != 0 ||
		p.GenesisBlock.Header.MerkleRoot.String() != "7e88256720840d89bd12ea14616f212a59ac6ded579fbe99977530156833af30" {
		t.Fatal("Phase-A genesis header moved")
	}
}

type genesisVector struct {
	Format    string `json:"format"`
	Candidate bool   `json:"candidate"`
	Inputs    struct {
		Timestamp      int64  `json:"timestamp"`
		Message        string `json:"message"`
		LaunchHashRate uint64 `json:"launch_hashrate"`
		Bits           string `json:"bits"`
	} `json:"inputs"`
	MerkleRoot string `json:"merkle_root"`
	Nonce      uint32 `json:"nonce"`
	Header     string `json:"header"`
	Hash       string `json:"hash"`
	Block      string `json:"block"`
}

// TestProductionGenesisMatchesVector checks the compiled production genesis
// against the frozen vector that reference_genesis.py derives independently.
func TestProductionGenesisMatchesVector(t *testing.T) {
	path := "testdata/production-genesis/vector.json"
	if ProductionGenesisLaunchHashRate == 0 {
		path = "testdata/production-genesis/vector-easystart.json" // slugproductioneasystart
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v genesisVector
	if err = json.Unmarshal(raw, &v); err != nil || v.Format != "slug-genesis-vector-v2" {
		t.Fatal("vector", err)
	}
	p := &ProductionNetParams
	if v.Inputs.LaunchHashRate != ProductionGenesisLaunchHashRate || fmt.Sprintf("%08x", p.GenesisBlock.Header.Bits) != v.Inputs.Bits {
		t.Fatal("production genesis bits or launch hash rate differ from the vector")
	}
	var block bytes.Buffer
	if err = p.GenesisBlock.Serialize(&block); err != nil || hex.EncodeToString(block.Bytes()) != v.Block {
		t.Fatal("production genesis bytes differ from the vector")
	}
	if hex.EncodeToString(block.Bytes()[:80]) != v.Header || p.GenesisBlock.Header.MerkleRoot.String() != v.MerkleRoot ||
		p.GenesisBlock.Header.Nonce != v.Nonce || p.GenesisBlock.Header.Timestamp.Unix() != v.Inputs.Timestamp {
		t.Fatal("production genesis header differs from the vector")
	}
	if ProductionGenesisCandidate != v.Candidate || ProductionGenesisHashHex != v.Hash {
		t.Fatal("candidate marker or genesis hash literal differs from the vector")
	}
	if !wire.TestPoW {
		if p.GenesisHash.String() != v.Hash || p.GenesisBlock.BlockHash().String() != v.Hash {
			t.Fatal("production genesis hash differs from the vector", p.GenesisHash)
		}
	} else if *p.GenesisHash != p.GenesisBlock.BlockHash() {
		t.Fatal("test proof of work did not rehash the production genesis")
	}
	// A rehearsal candidate must say so in block 0 (the easy-start twin is
	// marked by its zero launch hash rate instead).
	if ProductionGenesisCandidate && ProductionGenesisLaunchHashRate != 0 && !bytes.Contains(p.GenesisBlock.Transactions[0].TxIn[0].SignatureScript, []byte("Not production")) {
		t.Fatal("candidate genesis does not declare itself in its coinbase")
	}
}

// TestProductionNetworkIdentity checks that the production network is
// distinct from the retired Phase-A chain, registered, and keeps Phase A's
// economics.
func TestProductionNetworkIdentity(t *testing.T) {
	p, m := &ProductionNetParams, &PhaseANetParams
	sum := sha256.Sum256([]byte("SLUG production network"))
	var magic [4]byte
	for i := range magic {
		magic[i] = sum[i] | 0x80
	}
	var wireMagic [4]byte
	wireMagic[0], wireMagic[1], wireMagic[2], wireMagic[3] = byte(p.Net), byte(p.Net>>8), byte(p.Net>>16), byte(p.Net>>24)
	// BitcoinNet is written little-endian on the wire.
	if p.Net != wire.ProductionNet || wireMagic != [4]byte{0xf9, 0xc2, 0xcc, 0xc9} || [4]byte{magic[3], magic[2], magic[1], magic[0]} != wireMagic {
		t.Fatalf("production magic %#x does not follow its documented derivation %x", uint32(p.Net), magic)
	}
	if p.Name != "slugprod" || p.Net == m.Net || p.DefaultPort == m.DefaultPort || *p.GenesisHash == *m.GenesisHash {
		t.Fatal("production network is not distinct from Phase A")
	}
	if err := Register(p); err != ErrDuplicateNet {
		t.Fatal("production network is not registered", err)
	}
	if p.BIP0034Height != 1 || p.BIP0065Height != 1 || p.BIP0066Height != 1 || ProductionScriptActivationHeight != 1 {
		t.Fatal("production BIP34/65/66 do not activate at block 1")
	}
	for _, d := range []int{DeploymentCSV, DeploymentSegwit, DeploymentTaproot} {
		if p.Deployments[d].AlwaysActiveHeight != 1 {
			t.Fatal("production deployment does not activate at block 1", d)
		}
	}
	// Everything else is Phase A's decided value (no new economics).
	same := func(name string, a, b any) {
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s differs from Phase A: %v vs %v", name, a, b)
		}
	}
	same("PowLimit", p.PowLimit, m.PowLimit)
	same("PowLimitBits", p.PowLimitBits, m.PowLimitBits)
	// Decided November 25: the genesis is calibrated to the launch
	// hash rate (EF-99), so its bits are harder than Phase A's minimum,
	// except in the test-only easy-start rehearsal variant; and timewarp
	// protection is enforced from block 1 (EF-101).
	if (ProductionGenesisLaunchHashRate == 0) != (p.GenesisBlock.Header.Bits == m.GenesisBlock.Header.Bits) {
		t.Errorf("production genesis bits %08x with launch hash rate %d", p.GenesisBlock.Header.Bits, ProductionGenesisLaunchHashRate)
	}
	if !p.EnforceBIP94 || !p.EnforcePeriodTimespanFloor || m.EnforceBIP94 || m.EnforcePeriodTimespanFloor {
		t.Error("timewarp protection must be on for production only")
	}
	same("CoinbaseMaturity", p.CoinbaseMaturity, m.CoinbaseMaturity)
	same("SubsidyReductionInterval", p.SubsidyReductionInterval, m.SubsidyReductionInterval)
	same("TargetTimespan", p.TargetTimespan, m.TargetTimespan)
	same("TargetTimePerBlock", p.TargetTimePerBlock, m.TargetTimePerBlock)
	same("RetargetAdjustmentFactor", p.RetargetAdjustmentFactor, m.RetargetAdjustmentFactor)
	same("ReduceMinDifficulty", p.ReduceMinDifficulty, m.ReduceMinDifficulty)
	same("PoWNoRetargeting", p.PoWNoRetargeting, m.PoWNoRetargeting)
	same("GenerateSupported", p.GenerateSupported, m.GenerateSupported)
	// The ceremony rotates the checkpoint key (decided November 25); until it
	// does, the production network names the retiring Phase-A key.
	if ProductionCheckpointKeyRotated == reflect.DeepEqual(p.CheckpointPublicKey, m.CheckpointPublicKey) || len(p.CheckpointPublicKey) != 32 {
		t.Error("production checkpoint key does not match ProductionCheckpointKeyRotated")
	}
	same("RuleChangeActivationThreshold", p.RuleChangeActivationThreshold, m.RuleChangeActivationThreshold)
	same("MinerConfirmationWindow", p.MinerConfirmationWindow, m.MinerConfirmationWindow)
	same("RelayNonStdTxs", p.RelayNonStdTxs, m.RelayNonStdTxs)
	same("Bech32HRPSegwit", p.Bech32HRPSegwit, m.Bech32HRPSegwit)
	same("address IDs", [5]byte{p.PubKeyHashAddrID, p.ScriptHashAddrID, p.PrivateKeyID, p.WitnessPubKeyHashAddrID, p.WitnessScriptHashAddrID},
		[5]byte{m.PubKeyHashAddrID, m.ScriptHashAddrID, m.PrivateKeyID, m.WitnessPubKeyHashAddrID, m.WitnessScriptHashAddrID})
	same("HD IDs", [2][4]byte{p.HDPrivateKeyID, p.HDPublicKeyID}, [2][4]byte{m.HDPrivateKeyID, m.HDPublicKeyID})
	if p.HDCoinType != 1397511495 || m.HDCoinType != 0 {
		t.Errorf("HDCoinType: production %d, Phase A %d", p.HDCoinType, m.HDCoinType)
	}
	same("genesis coinbase value", p.GenesisBlock.Transactions[0].TxOut[0].Value, m.GenesisBlock.Transactions[0].TxOut[0].Value)
	same("genesis coinbase script", p.GenesisBlock.Transactions[0].TxOut[0].PkScript, m.GenesisBlock.Transactions[0].TxOut[0].PkScript)
	// The production genesis uses the 128 MiB proof of work from block 0.
	if p.GenesisBlock.Header.Timestamp.Unix() < 1795500000 {
		t.Fatal("production genesis predates the 128 MiB proof of work")
	}
}
