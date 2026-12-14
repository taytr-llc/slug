# slugd

`slugd` is the full node for the SLUG chain. It is a fork of
[btcd](https://github.com/btcsuite/btcd), so its peer-to-peer protocol, block
and transaction formats, script system and JSON-RPC interface work the way
they do in btcd. This repository contains only the chain: the node, its
libraries and its command-line tools.

## The chain

| | |
|---|---|
| Proof of work | Argon2id over the 80-byte block header (1 pass, 1 lane, 32-byte digest); 128 MiB memory for headers timestamped from 2026-11-24 06:00 UTC, 256 MiB before |
| Block interval | 2 minutes |
| Difficulty | retargets every 2,016 blocks, with BIP94 timewarp protection |
| Block subsidy | 10 SLUG, halving every 1,050,000 blocks |
| Coinbase maturity | 100 blocks |
| Script rules | BIP34, BIP65, BIP66, CSV, SegWit and Taproot from block 1 |
| Finality checkpoints | relayed over P2P; constrain chain selection (see below) |
| P2P port | 29433 |
| RPC port | 29432 |
| DNS seed | `node.slugnight.com` (not live yet; see [Joining the network](#joining-the-network)) |

### Address and key formats

| | |
|---|---|
| Native SegWit (bech32 / bech32m) | human-readable part `slug`, e.g. `slug1q...` |
| P2PKH version byte | `0x53` |
| P2SH version byte | `0x47` |
| WIF private key prefix | `0xd3` |
| Extended public key version | `0x534c5547` (ASCII `SLUG`) |
| Extended private key version | `0x736c7567` (ASCII `slug`) |
| BIP44 coin type | 1397511495 (`0x534C5547`), pending SLIP-0044 registration |

### Finality checkpoints

SLUG is mined on ordinary CPUs, so the total hash rate is small and a short
burst of rented computing could rewrite recent blocks. To bound that, an
operator key signs a checkpoint over a block 3 confirmations deep, and every
node that knows the network's finality public key refuses any chain that does
not contain the latest checkpoint it has seen. Proof of work still chooses
among the blocks above the checkpoint. If the signer stops, the chain keeps
running on proof of work alone.

Finality depends on that one signing key, held by the network operator. Read
`getfinality` (below) to see the checkpoint your node enforces.

### Signed checkpoint declarations (report-only)

Separately from finality, an operator can publish signed checkpoint
declarations as JSON files. A node loads them with `--signedcheckpoint` and
reports their status against its own chain through `getcheckpointinfo`. They
are report-only: they never change block validation, relay or chain
selection, and they never enable btcd's fast-add checkpoint shortcuts. Only
the P2P finality checkpoints above constrain chain selection.

Neither mechanism reads application data. The node validates and relays
transactions by consensus and standardness rules only, whatever their
`OP_RETURN` outputs carry.

## Joining the network

The DNS seed `node.slugnight.com` does not resolve yet. Until it does, point
your node at the public seed node directly:

```sh
./slugd --rpcuser=<user> --rpcpass=<password> --addpeer=thomas.proxy.rlwy.net:30278
```

or add `addpeer=thomas.proxy.rlwy.net:30278` to `slug.conf`. The seed
listens on a proxied port, so use the address exactly as written here rather
than the default P2P port.

## Build

Go 1.26.10 or later.

```sh
go build -o slugd .
go build -o slugctl ./cmd/slugctl
```

The repository is a Go workspace (`go.work`): the chain libraries
(`address`, `btcec`, `btcutil`, `chaincfg`, `chainhash`, `psbt`, `txscript`,
`v2transport`, `wire`) are separate modules resolved from this checkout.

## Run

```sh
./slugd --rpcuser=<user> --rpcpass=<password>
```

Data lives in `~/.slug` (Linux), `~/Library/Application Support/Slug`
(macOS) or `%LOCALAPPDATA%\Slug` (Windows). `sample-slug.conf` lists every
option; copy it to `slug.conf` in that directory to set them there. The RPC
server uses TLS with a self-signed certificate (`rpc.cert`) created on first
start.

```sh
./slugctl --rpcuser=<user> --rpcpass=<password> getblockchaininfo
./slugctl --rpcuser=<user> --rpcpass=<password> getfinality
```

`slugd` does not hold keys. For a wallet, see the separate `slugwallet`
repository. Exchanges and other services should read
[docs/EXCHANGE_GUIDE.md](docs/EXCHANGE_GUIDE.md).

## Tests

```sh
go test ./...
```

Some suites are bound to test fixtures and pass only under test-only build
tags, which must never be used for a real node:

- `slugphasea` replays the fixtures of SLUG's retired first network. The
  root package, `database` and `netsync` suites need it:
  `go test -tags=slugphasea . ./database/... ./netsync/...`.
- `slugtestpow` swaps Argon2id for a cheap hash, which makes the
  proof-of-work-heavy `blockchain` and `integration` suites fast:
  `go test -tags=slugtestpow ./blockchain/...`.

## License

ISC, as btcd. See [LICENSE](LICENSE).
