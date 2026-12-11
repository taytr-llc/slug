// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package chaincfg

// productionFinalityPublicKey is the production network's finality signing
// key (finality.go): the Ed25519 public key a signing node logs at start as
// "FINALITY: signer public_key=..." It is online by design, unlike the
// offline signed checkpoint key. Generated Dec 7, 2026
// 03:08Z.
var productionFinalityPublicKey = []byte{
	0x4f, 0xbe, 0x12, 0x38, 0x92, 0xf7, 0xfa, 0x20,
	0x82, 0x9a, 0xe6, 0x29, 0x66, 0x4f, 0x0f, 0x55,
	0x9b, 0x22, 0x24, 0x13, 0x61, 0x20, 0xe1, 0x69,
	0xb4, 0x5d, 0x1d, 0x6d, 0x49, 0xd0, 0x2d, 0x63,
}
