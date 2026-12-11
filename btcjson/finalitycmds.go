// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package btcjson

// GetFinalityCmd requests the node's finality checkpoint state.
type GetFinalityCmd struct{}

// NewGetFinalityCmd returns a getfinality command.
func NewGetFinalityCmd() *GetFinalityCmd { return &GetFinalityCmd{} }

// GetFinalityResult is the latest enforced finality checkpoint and its depth
// on the best chain.
type GetFinalityResult struct {
	Enforced      bool   `json:"enforced"`
	PublicKey     string `json:"publickey,omitempty"`
	BestHeight    int32  `json:"bestheight"`
	Height        int32  `json:"height"`
	Hash          string `json:"hash,omitempty"`
	Confirmations int32  `json:"confirmations"`
	SignerDepth   int32  `json:"signerdepth"`
}

func init() {
	MustRegisterCmd("getfinality", (*GetFinalityCmd)(nil), 0)
}
