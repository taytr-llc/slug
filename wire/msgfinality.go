// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package wire

import (
	"fmt"
	"io"

	"github.com/taytr-llc/slug/chainhash/v2"
)

// CmdFinality is the SLUG finality checkpoint message. Nodes that predate it
// ignore it as an unknown message after the handshake.
const CmdFinality = "finality"

// FinalitySignatureSize is the Ed25519 signature length.
const FinalitySignatureSize = 64

// MsgFinality carries one operator-signed finality checkpoint: the block at
// Height with Hash is final, and nodes that enforce finality refuse any
// chain that does not contain it. The network and genesis are bound by the
// signature (chaincfg.FinalityCheckpoint), not carried on the wire.
type MsgFinality struct {
	Version   uint32
	Height    int32
	Hash      chainhash.Hash
	Signature [FinalitySignatureSize]byte
}

// BtcDecode decodes r using the bitcoin protocol encoding into the receiver.
func (msg *MsgFinality) BtcDecode(r io.Reader, pver uint32, enc MessageEncoding) error {
	if err := readElements(r, &msg.Version, &msg.Height, &msg.Hash); err != nil {
		return err
	}
	if _, err := io.ReadFull(r, msg.Signature[:]); err != nil {
		return err
	}
	if msg.Height <= 0 {
		return messageError("MsgFinality.BtcDecode", fmt.Sprintf("invalid finality height %d", msg.Height))
	}
	return nil
}

// BtcEncode encodes the receiver to w using the bitcoin protocol encoding.
func (msg *MsgFinality) BtcEncode(w io.Writer, pver uint32, enc MessageEncoding) error {
	if err := writeElements(w, msg.Version, msg.Height, &msg.Hash); err != nil {
		return err
	}
	_, err := w.Write(msg.Signature[:])
	return err
}

// Command returns the protocol command string for the message.
func (msg *MsgFinality) Command() string { return CmdFinality }

// MaxPayloadLength returns the maximum length the payload can be.
func (msg *MsgFinality) MaxPayloadLength(pver uint32) uint32 {
	return 4 + 4 + chainhash.HashSize + FinalitySignatureSize
}
