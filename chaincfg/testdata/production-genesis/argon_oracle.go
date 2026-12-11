//go:build ignore

// Copyright (c) 2026 The SLUG developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// This standalone oracle deliberately imports no SLUG package. Run it with
// go run argon_oracle.go MEMORY_KIB HEADER_HEX [HEADER_HEX ...], or with the
// single header argument "-" to read whitespace-separated headers from
// standard input (a calibrated genesis needs thousands). Each fixed 80-byte
// header receives exactly one Argon2id computation (time 1, the given memory,
// one lane, 32 bytes) with the header as both password and salt. Headers are
// hashed on up to 8 goroutines; results keep the input order.
package main

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"sync"

	"golang.org/x/crypto/argon2"
)

type result struct {
	Header   string `json:"header"`
	Digest   string `json:"digest"`
	WorkHash string `json:"work_hash"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) < 3 {
		return fmt.Errorf("usage: go run argon_oracle.go MEMORY_KIB (HEADER_HEX ... | -)")
	}
	memory, err := strconv.ParseUint(os.Args[1], 10, 32)
	if err != nil || (memory != 128*1024 && memory != 256*1024) {
		return fmt.Errorf("memory must be 131072 or 262144 KiB")
	}
	encoded := os.Args[2:]
	if len(encoded) == 1 && encoded[0] == "-" {
		encoded = nil
		scanner := bufio.NewScanner(os.Stdin)
		scanner.Split(bufio.ScanWords)
		for scanner.Scan() {
			encoded = append(encoded, scanner.Text())
		}
		if err := scanner.Err(); err != nil {
			return err
		}
	}
	headers := make([][]byte, len(encoded))
	for i, e := range encoded {
		if len(e) != 160 {
			return fmt.Errorf("header must have exactly 160 hexadecimal characters")
		}
		if headers[i], err = hex.DecodeString(e); err != nil {
			return fmt.Errorf("invalid header: %w", err)
		}
	}
	results := make([]result, len(headers))
	next := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < min(8, runtime.NumCPU()); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				header := headers[i]
				digest := argon2.IDKey(header, header, 1, uint32(memory), 1, 32)
				var display [32]byte
				for j := range display {
					display[j] = digest[len(digest)-1-j]
				}
				results[i] = result{
					Header:   hex.EncodeToString(header),
					Digest:   hex.EncodeToString(digest),
					WorkHash: hex.EncodeToString(display[:]),
				}
			}
		}()
	}
	for i := range headers {
		next <- i
	}
	close(next)
	wg.Wait()
	return json.NewEncoder(os.Stdout).Encode(results)
}
