// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"net"
	"testing"
)

// A permanent peer named by host keeps its name, so every reconnect dial
// resolves it again (the seed moves when it is redeployed, Dec 7).
func TestAddrStringKeepsHostNames(t *testing.T) {
	a, err := addrStringToNetAddr("seed.example.invalid:29333")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.(*hostnameAddr); !ok || a.String() != "seed.example.invalid:29333" || a.Network() != "tcp" {
		t.Fatalf("%T %v %v", a, a, a.Network())
	}
	ip, err := addrStringToNetAddr("127.0.0.1:8333")
	if err != nil {
		t.Fatal(err)
	}
	if tcp, ok := ip.(*net.TCPAddr); !ok || tcp.Port != 8333 {
		t.Fatalf("%T %v", ip, ip)
	}
	if _, err := addrStringToNetAddr("no-port"); err == nil {
		t.Fatal("no port accepted")
	}
}
