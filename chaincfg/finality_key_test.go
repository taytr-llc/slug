// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package chaincfg

import (
	"encoding/hex"
	"testing"
)

// The production finality key is the one its signing node logged on Dec 7.
func TestProductionFinalityKey(t *testing.T) {
	if got := hex.EncodeToString(productionFinalityPublicKey); got != "4fbe123892f7fa20829ae629664f0f559b2224136120e169b45d1d6d49d02d63" {
		t.Fatal(got)
	}
}
