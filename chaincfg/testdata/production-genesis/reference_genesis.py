#!/usr/bin/env python3
"""Independent oracle for SLUG genesis vectors (docs/design/PRODUCTION_GENESIS.md).

Python constructs every genesis byte itself from the vector's inputs: the
coinbase signature script (push of the little-endian bits, push of 0x04, push
of the message), the coinbase transaction, its double-SHA256 txid (the merkle
root of a one-transaction block), the 80-byte header and the full block. It
imports no SLUG code. The standalone argon_oracle.go (standard library plus
x/crypto/argon2 only) supplies the Argon2id digests.

It derives the bits independently from the vector's launch hash rate H
(Argon2id hashes per second; EF-99, decided November 25): the
target is floor(2^256 / (120 * H)) - 1, at most PowLimit 2^255 - 1, in compact
form; H = 0 is the uncalibrated minimum difficulty 207fffff (the easy-start
rehearsal variant only). It then checks that the vector's nonce meets the
target and that every lower nonce does not (the builder's "lowest nonce"
rule), and compares every field.

As a control it first rebuilds the Phase-A genesis from its published inputs
and requires the known hash 7893676099cf...e246cd, proving the construction
matches a block the network actually uses.

    python3 -I chaincfg/testdata/production-genesis/reference_genesis.py [vector.json ...] [--max-lower N]

Without a path it checks both committed vectors: vector.json (calibrated) and
vector-easystart.json. --max-lower bounds the lowest-nonce proof (default
200,000 lower nonces, each one 128 MiB Argon2id hash; a calibrated genesis
needs about 120 * H of them).

It never mines beyond the vector's own nonce, signs, publishes or contacts a
node. Go dependency/toolchain downloads are disabled.
"""

import hashlib
import json
import os
from pathlib import Path
import struct
import subprocess
import sys
from datetime import datetime, timezone

POW_128_ACTIVATION = 1795500000
MAX_LOWER_NONCES = 200_000
# D32 block spacing and the change-set-2 proof-of-work limit, from the spec.
TARGET_SPACING_SECONDS = 120
POW_LIMIT = 2**255 - 1
POW_LIMIT_BITS = 0x207FFFFF

PHASE_A = {
    "version": 1,
    "timestamp": 1794700800,
    "message": "SLUG genesis, November 15 2026. Every fighter starts somewhere.",
    "bits": "207fffff",
    "coinbase_value": 1000000000,
    "coinbase_pkscript": "6a04534c5547",
    "nonce": 0,
    "hash": "7893676099cf9985bb198dfb6a347d9422a19f2422cf3326a999a7230ce246cd",
    "merkle_root": "7e88256720840d89bd12ea14616f212a59ac6ded579fbe99977530156833af30",
}


def sha256d(value):
    return hashlib.sha256(hashlib.sha256(value).digest()).digest()


def push(data):
    if len(data) <= 75:
        return bytes((len(data),)) + data
    if len(data) <= 0xFF:
        return b"\x4c" + bytes((len(data),)) + data
    return b"\x4d" + struct.pack("<H", len(data)) + data


def compact_size(value):
    if value < 253:
        return bytes((value,))
    if value <= 0xFFFF:
        return b"\xfd" + struct.pack("<H", value)
    return b"\xfe" + struct.pack("<I", value)


def coinbase_script(bits, message):
    return push(struct.pack("<I", bits)) + push(b"\x04") + push(message.encode("ascii"))


def coinbase_tx(inputs):
    bits = int(inputs["bits"], 16)
    script = coinbase_script(bits, inputs["message"])
    if len(script) > 100:
        raise AssertionError("coinbase script exceeds 100 bytes")
    pk = bytes.fromhex(inputs["coinbase_pkscript"])
    return (
        struct.pack("<i", 1)
        + compact_size(1)
        + b"\x00" * 32
        + struct.pack("<I", 0xFFFFFFFF)
        + compact_size(len(script))
        + script
        + struct.pack("<I", 0xFFFFFFFF)
        + compact_size(1)
        + struct.pack("<q", inputs["coinbase_value"])
        + compact_size(len(pk))
        + pk
        + struct.pack("<I", 0)
    ), script


def header(inputs, merkle_root_internal, nonce):
    return (
        struct.pack("<i", inputs["version"])
        + b"\x00" * 32
        + merkle_root_internal
        + struct.pack("<I", inputs["timestamp"])
        + struct.pack("<I", int(inputs["bits"], 16))
        + struct.pack("<I", nonce)
    )


def target(bits):
    exponent = bits >> 24
    mantissa = bits & 0x007FFFFF
    if bits & 0x00800000:
        raise AssertionError("negative compact target")
    if exponent <= 3:
        return mantissa >> (8 * (3 - exponent))
    return mantissa << (8 * (exponent - 3))


def compact(value):
    """Compact encoding of a positive target (Bitcoin's GetCompact)."""
    if value <= 0:
        raise AssertionError("target must be positive")
    size = (value.bit_length() + 7) // 8
    if size <= 3:
        mantissa = value << (8 * (3 - size))
    else:
        mantissa = value >> (8 * (size - 3))
    if mantissa & 0x00800000:
        mantissa >>= 8
        size += 1
    return (size << 24) | mantissa


def launch_bits(launch_hashrate):
    """Genesis bits for a launch network of launch_hashrate hashes/second."""
    if launch_hashrate == 0:
        return POW_LIMIT_BITS
    value = 2**256 // (TARGET_SPACING_SECONDS * launch_hashrate) - 1
    return POW_LIMIT_BITS if value > POW_LIMIT else compact(value)


def memory_kib(timestamp):
    return 128 * 1024 if timestamp >= POW_128_ACTIVATION else 256 * 1024


def argon_hashes(memory, headers):
    repo = Path(__file__).resolve().parents[3]
    oracle = Path(__file__).with_name("argon_oracle.go").resolve()
    environment = os.environ.copy()
    environment.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOFLAGS="")
    # Headers go on standard input: a calibrated genesis needs thousands.
    result = subprocess.run(
        ["go", "run", str(oracle), str(memory), "-"],
        cwd=repo / "chaincfg",
        env=environment,
        input="\n".join(headers),
        check=True,
        capture_output=True,
        text=True,
        timeout=600 + len(headers),
    )
    records = json.loads(result.stdout)
    if len(records) != len(headers):
        raise AssertionError("oracle returned an unexpected result count")
    out = []
    for h, record in zip(headers, records):
        digest = bytes.fromhex(record["digest"])
        if record["header"] != h or len(digest) != 32 or record["work_hash"] != digest[::-1].hex():
            raise AssertionError("oracle returned a malformed record")
        out.append(record["work_hash"])
    return out


def rebuild(inputs, nonce):
    tx, script = coinbase_tx(inputs)
    root_internal = sha256d(tx)
    headers = [header(inputs, root_internal, n).hex() for n in range(nonce + 1)]
    hashes = argon_hashes(memory_kib(inputs["timestamp"]), headers)
    limit = target(int(inputs["bits"], 16))
    for n, h in enumerate(hashes):
        meets = int(h, 16) <= limit
        if n < nonce and meets:
            raise AssertionError(f"lower nonce {n} already meets the target")
        if n == nonce and not meets:
            raise AssertionError("nonce does not meet the target")
    block = bytes.fromhex(headers[-1]) + compact_size(1) + tx
    return {
        "coinbase_script": script.hex(),
        "coinbase_tx": tx.hex(),
        "merkle_root": root_internal[::-1].hex(),
        "header": headers[-1],
        "hash": hashes[-1],
        "block": block.hex(),
    }


def check_phase_a():
    got = rebuild(PHASE_A, PHASE_A["nonce"])
    if got["hash"] != PHASE_A["hash"] or got["merkle_root"] != PHASE_A["merkle_root"]:
        raise AssertionError(f"Phase-A control mismatch: {got['hash']} {got['merkle_root']}")


def check_vector(path, max_lower):
    vector = json.loads(Path(path).read_text())
    if vector["format"] != "slug-genesis-vector-v2":
        raise AssertionError("unknown vector format")
    inputs = vector["inputs"]
    rate = inputs["launch_hashrate"]
    if not isinstance(rate, int) or rate < 0:
        raise AssertionError("launch_hashrate must be a non-negative integer")
    if int(inputs["bits"], 16) != launch_bits(rate) or inputs["bits"] != f"{launch_bits(rate):08x}":
        raise AssertionError(f"bits {inputs['bits']} do not derive from launch_hashrate {rate} ({launch_bits(rate):08x})")
    if rate == 0 and not vector["candidate"]:
        raise AssertionError("the production genesis must be calibrated (launch_hashrate > 0)")
    if target(int(inputs["bits"], 16)) > POW_LIMIT:
        raise AssertionError("bits exceed the proof-of-work limit")
    when = datetime.fromtimestamp(inputs["timestamp"], tz=timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    if inputs["timestamp_utc"] != when:
        raise AssertionError("timestamp_utc does not match timestamp")
    if inputs["timestamp"] < POW_128_ACTIVATION or vector["argon2_memory_kib"] != 128 * 1024:
        raise AssertionError("a production genesis must use the 128 MiB proof of work")
    if not 0 <= vector["nonce"] <= max_lower:
        raise AssertionError("nonce beyond the oracle's lowest-nonce check bound")
    got = rebuild(inputs, vector["nonce"])
    for key, value in got.items():
        if vector[key] != value:
            raise AssertionError(f"{key}: vector {vector[key]} oracle {value}")
    return vector


def main():
    args = sys.argv[1:]
    max_lower = MAX_LOWER_NONCES
    if "--max-lower" in args:
        i = args.index("--max-lower")
        max_lower = int(args[i + 1])
        del args[i : i + 2]
    paths = args or [Path(__file__).with_name("vector.json"), Path(__file__).with_name("vector-easystart.json")]
    check_phase_a()
    print("oracle: Phase-A control ok")
    for path in paths:
        vector = check_vector(path, max_lower)
        rate = vector["inputs"]["launch_hashrate"]
        print(
            f"oracle: {Path(path).name}: launch_hashrate {rate} H/s, bits {vector['inputs']['bits']}, "
            f"nonce {vector['nonce']} (every lower nonce checked), hash {vector['hash']} ok"
        )


if __name__ == "__main__":
    main()
