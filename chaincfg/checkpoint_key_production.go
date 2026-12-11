// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package chaincfg

// productionCheckpointPublicKey is the production network's Ed25519 signed
// checkpoint key (report-only declarations, never consensus). Decided
// November 25: a new key, generated offline at the genesis ceremony, whose
// public half scripts/genesis-ceremony.sh writes here
// (-checkpoint-key <64 hex digits>). Until then this is the retiring Phase-A
// key; ProductionCheckpointKeyRotated reports which one this build carries.
const ProductionCheckpointKeyRotated = false

var productionCheckpointPublicKey = []byte{
	0x81, 0x13, 0x49, 0x55, 0x6e, 0xa7, 0x92, 0x06,
	0x0e, 0xdb, 0xb0, 0x51, 0x8d, 0xd3, 0xa5, 0x13,
	0xc5, 0x90, 0x6a, 0xbe, 0x49, 0x5a, 0x81, 0xea,
	0xf6, 0x29, 0xab, 0xd5, 0x90, 0x0c, 0x44, 0xa3,
}
