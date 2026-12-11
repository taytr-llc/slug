//go:build rpctest
// +build rpctest

package integration

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/taytr-llc/slug/btcjson"
	"github.com/taytr-llc/slug/chaincfg/v2"
	"github.com/taytr-llc/slug/chainhash/v2"
	"github.com/taytr-llc/slug/integration/rpctest"
)

func getFinality(t *testing.T, h *rpctest.Harness) btcjson.GetFinalityResult {
	t.Helper()
	raw, err := h.Client.RawRequest("getfinality", nil)
	if err != nil {
		t.Fatal(err)
	}
	var r btcjson.GetFinalityResult
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func bestHash(t *testing.T, h *rpctest.Harness) (chainhash.Hash, int32) {
	t.Helper()
	hash, height, err := h.Client.GetBestBlock()
	if err != nil {
		t.Fatal(err)
	}
	return *hash, height
}

// A signing node signs, an ordinary node adopts its checkpoints over P2P,
// and a privately mined longer chain forking below them never replaces the
// finalized chain (finality checkpoints part A, decided Dec 7).
func TestFinalityOverP2P(t *testing.T) {
	keyFile := filepath.Join(t.TempDir(), "finality.key")
	seed := chaincfg.RegtestFinalitySeed
	if err := os.WriteFile(keyFile, []byte(hex.EncodeToString(seed[:])+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	params := &chaincfg.RegressionNetParams
	harness := func(args ...string) *rpctest.Harness {
		h, err := rpctest.New(params, nil, args, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := h.SetUp(false, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { h.TearDown() })
		return h
	}
	signer := harness("--finalitykeyfile=" + keyFile)
	follower := harness()
	attacker := harness()

	if _, err := signer.Client.Generate(6); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "signer signs", func() bool { f := getFinality(t, signer); return f.Enforced && f.Height == 4 && f.Confirmations == 3 })
	if err := rpctest.ConnectNode(follower, signer); err != nil {
		t.Fatal(err)
	}
	want, _ := bestHash(t, signer)
	waitFor(t, "follower sync", func() bool { h, _ := bestHash(t, follower); return h == want })
	waitFor(t, "follower finality", func() bool { return getFinality(t, follower).Height == 4 })

	// The attacker mines a longer chain alone, then connects.
	if _, err := attacker.Client.Generate(12); err != nil {
		t.Fatal(err)
	}
	if err := rpctest.ConnectNode(attacker, follower); err != nil {
		t.Fatal(err)
	}
	// A fresh block makes the attacker announce its chain.
	if _, err := attacker.Client.Generate(1); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Second)
	if h, height := bestHash(t, follower); h != want {
		t.Fatalf("follower moved to the attacker's chain: tip %d %v", height, h)
	}

	// The finalized chain still advances, and checkpoints keep flowing.
	if _, err := signer.Client.Generate(3); err != nil {
		t.Fatal(err)
	}
	want, _ = bestHash(t, signer)
	waitFor(t, "follower follows signer", func() bool { h, _ := bestHash(t, follower); return h == want })
	waitFor(t, "follower finality advances", func() bool { return getFinality(t, follower).Height == 7 })
	// The attacker's own node learned the checkpoint and left its chain.
	waitFor(t, "attacker rejoins", func() bool { h, _ := bestHash(t, attacker); return h == want })
}
