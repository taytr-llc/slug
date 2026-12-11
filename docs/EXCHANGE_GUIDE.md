# Integrating SLUG: a guide for exchanges and services

This guide covers what a service that accepts SLUG deposits and sends SLUG
withdrawals needs to know. SLUG is a btcd fork, so anything you already do
for a btcd or Bitcoin Core node mostly carries over: the differences are the
network parameters, the address formats and the finality checkpoints.

## Run a node

Run your own `slugd` and do not rely on a third-party RPC endpoint for
deposit decisions.

```sh
./slugd --rpcuser=<user> --rpcpass=<password> --txindex
```

`--txindex` lets `getrawtransaction` find any transaction; add `--addrindex`
if you want `searchrawtransactions` by address. Mainnet ports are 29433
(P2P) and 29432 (RPC, TLS).

## RPC basics

The JSON-RPC interface is btcd's. The calls most integrations need:

| Call | Use |
|---|---|
| `getblockchaininfo` | chain name, height, best block, soft-fork status |
| `getbestblockhash`, `getblockcount` | current tip |
| `getblockhash <height>`, `getblock <hash> 2` | walk blocks and their transactions |
| `getrawtransaction <txid> 1` | decode a transaction (needs `--txindex` for non-wallet, non-mempool transactions) |
| `sendrawtransaction <hex>` | broadcast a signed withdrawal |
| `getfinality` | the finality checkpoint this node enforces |
| `estimatefee` | fee estimate in SLUG per kB |

Over the websocket endpoint, `notifyblocks` pushes connected and
disconnected blocks; handle disconnections, because a block above the
latest checkpoint can still be replaced by a reorganization.

`slugd` holds no keys. Use your own key management, or `slugwallet`
(a btcwallet fork) against your node.

## Addresses

| Type | Format |
|---|---|
| P2WPKH, P2WSH (SegWit v0) | bech32, prefix `slug1q` |
| P2TR (Taproot) | bech32m, prefix `slug1p` |
| P2PKH | Base58Check, version byte `0x53` |
| P2SH | Base58Check, version byte `0x47` |

Private keys in WIF use prefix `0xd3`. Extended keys use version bytes
`0x534c5547` (public, ASCII `SLUG`) and `0x736c7567` (private, ASCII `slug`).

**Coin type.** SLUG's BIP44 coin type is 1397511495 (`0x534C5547`), so a
BIP84 account path is `m/84'/1397511495'/0'`. Its registration in SLIP-0044
is pending.

## Crediting deposits

Credit a deposit only when both of these hold:

1. The block containing the deposit is at or below the height of the latest
   finality checkpoint (`getfinality` → `height`) on your node, and your
   node's chain contains that checkpoint (`getblockhash <height>` equals
   `getfinality` → `hash`).
2. The deposit has at least **10 confirmations** (about 20 minutes at the
   2-minute block interval).

Checkpoints are signed over a block 3 confirmations deep (`signerdepth`),
so condition 1 normally holds well before condition 2.

### `getfinality`

```json
{
  "enforced": true,
  "publickey": "<ed25519 public key, hex>",
  "bestheight": 12345,
  "height": 12342,
  "hash": "<block hash of the checkpoint>",
  "confirmations": 4,
  "signerdepth": 3
}
```

- `enforced`: the node knows the network's finality key. If this is
  `false`, your node is misconfigured or out of date: do not credit.
- `height`, `hash`: the latest checkpoint the node has verified and enforces.
- `confirmations`: how deep that checkpoint is on your best chain (the tip
  counts as one); zero if your best chain does not contain it.

### When to pause deposits

If the finality `height` has not advanced for **30 minutes** (about 15
blocks), pause crediting new deposits and alert an operator. The chain keeps
running on proof of work alone when no checkpoints arrive, and without them
recent blocks are only as safe as SLUG's small CPU hash rate makes them.
Resume when checkpoints advance again.

### The trust assumption

Finality checkpoints are signed by a single key held by the network operator.
Nodes enforce whatever that key signs. Checkpoints therefore protect against
an outside party rewriting recent blocks with rented hash power, but they
depend on that key being kept safe and signing honestly. Factor that into
your own risk assessment.

## Withdrawals

Build and sign standard transactions (P2WPKH or P2TR recommended), then
broadcast with `sendrawtransaction`. Standardness rules are btcd's: dust
limits, a minimum relay fee, and at most one `OP_RETURN` output of up to 80
bytes.

## Transactions with application data

Some SLUG transactions carry an `OP_RETURN` output with data for
applications built on the chain. These are ordinary transactions: the
`OP_RETURN` output carries zero coins and the payload has no effect on
balances, scripts, validation, relay or consensus. The node does not
interpret these payloads, and nothing an application records is bound to
your coins or addresses, so you never need to read them. Treat them as you
would any `OP_RETURN` output.

## Checklist

- Own `slugd` node, with `--txindex`.
- `getfinality` reports `"enforced": true`.
- Credit a deposit only when its block is at or below the finality height
  on your chain **and** it has at least 10 confirmations.
- Pause deposits if the finality height stalls for 30 minutes.
- Handle block disconnections above the latest checkpoint.
- Use coin type 1397511495 for HD derivation.
