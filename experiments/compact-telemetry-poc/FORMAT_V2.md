# Suite v2 experimental formats and journal foundation

These are experimental formats, not production selections. Suite v1 and its
results are unchanged. The six v2 codecs use the existing `Codec` interface.
The Stage 1 local journal uses that interface independently of any wire codec;
it is not integrated with the v1 HTTP receiver.

## Schema and logical layout

The shared schema identifier is `telemetry-contract-v1`, schema version 1.
It defines the six current observation-contract metrics and their units:
soil water content (`m3/m3`), irrigation depth (`mm`),
evapotranspiration (`mm`), transpiration deficit fraction (`1`), biomass
(`t/ha`), and dry yield (`t/ha`). The canonical benchmark generator still uses
the original five metrics. JSON, CBOR, protobuf and packed columnar blocks
embed the ordered metric/unit dictionary and shared device, provider, source,
site, support and temporal-resolution metadata. Consequently the dictionary is
available offline without a registry, and its bytes are included in each block's
payload. R01 instead repeats complete observations in JSON Lines and carries a
versioned metadata header.

The six positional columns are record ID, sequence, dictionary index, value,
timestamp text and quality. JSON/CBOR use equivalent fields and protobuf uses
the versioned generated schema. Exact string timestamps and UUID spellings,
binary64 values, identity, zero/null and quality distinctions survive the
tested round trips. Blocks require common metadata; changes need a new block.
The current implementation supports only this dictionary and explicitly rejects
unknown versions, definitions and fields. It is not a schema registry, and
schema transitions, lifecycle and safe reclamation remain to be implemented.

## Packed columnar formats

All multibyte fixed-width integers, binary64 bit patterns and CRC fields are
little-endian. Strings are UTF-8 bytes preceded by an unsigned 16-bit byte
length. The `CLF2` and `CLD2` magic identifiers select fixed and delta forms;
both end in CRC-32/IEEE over the preceding bytes. The decoder rejects unknown
magic, incompatible dictionaries, invalid lengths and values, corrupt CRC,
invalid quality and trailing data. CRC is corruption detection, not
authentication. The entire block is limited to 1 MiB and 1,024 observations.

After magic and a uint16 record count, both forms encode the schema ID and six
shared metadata strings. A uint8 dictionary count and ordered metric/unit
string pairs follow. The record ID column contains one length-prefixed UUID
string per observation. Subsequent columns are sequences, metric indexes,
timestamps, quality and values, in that order. Metric indexes are uint8.

In `CLF2`, sequences are uint64; timestamps are length-prefixed original
strings; quality is one byte per observation; and every value occupies eight
bytes. A valid value contains its exact IEEE-754 binary64 bits. Non-valid
quality carries zero bits and reconstructs null, distinct from valid zero.

In `CLD2`, a sequence has a one-byte kind followed by a Go signed-varint delta
from the previous sequence, or a full uint64 when the delta cannot be
represented. The first delta is relative to zero. A timestamp has a one-byte
kind: canonical RFC3339Nano values use signed-varint Unix-second deltas,
uint32 nanoseconds and int16 UTC-offset minutes; noncanonical lexical forms or
unsupported offset ranges are stored as the original length-prefixed string.
The next timestamp's base is the preceding timestamp's Unix seconds even
after a string exception. Four two-bit quality codes fit in one byte
(`valid=0`, `missing=1`, `invalid=2`, `unsupported=3`); unused high bits must
be zero. Values remain lossless eight-byte binary64/null representations.

## Stage 1 journal organization

`LocalJournal` preserves block-based append-only segments and gives each
retention priority its own segment lane: P1 critical, P2 actuator, P3 routine,
and P4 debug. A block never mixes priorities. Retention considers lower
priorities first and oldest segments within a priority; it does not evict an
equal- or higher-priority segment to admit an incoming record. If capacity
cannot be made while preserving that rule, the incoming record is explicitly
rejected and recorded.

The protected `protected-state.bin` file has two CRC-protected generation
slots. It stores a persistent device UUID, the next per-device sequence,
pending allocated identities, and active policy/configuration references.
Allocation state is synchronized before `Append` exposes an identity. A block
is only reported `durably_confirmed` after its data sync and protected-state
completion succeed. Buffered, written-but-unconfirmed, rejected, known-lost,
and indeterminate outcomes are distinct. Sequences are never reused. If an
unreadable protected slot means the previous identity or allocation boundary
cannot be established, open fails closed rather than generating a new identity
or falling back to an unsafe sequence.

First-time initialization is allowed only when `protected-state.bin` is absent
and no existing loss ledger, loss summary, or telemetry lane indicates an
initialized journal. Missing state in an initialized journal fails closed.
When one slot is invalid, recovery accepts the remaining valid slot only when
the invalid slot's readable generation proves it is the immediately older
slot, its device identity matches, and its readable sequence watermark is not
newer. Invalid newest or inconsistent generation state fails closed. An
indeterminate protected-reference update also requires restart recovery before
the journal can accept more operations.

Recovery does not allocate or scan a bitmap proportional to the lifetime
sequence watermark. It reconciles the bounded set of protected pending
identities against retained block identities and bounded loss evidence. Known
historical eviction ranges remain explicit; unknown identity/count outcomes
remain indeterminate. Sequence values far above the former 1 MiB bitmap limit
are supported, and repeated restart does not enumerate every intervening
sequence. `MaxRecoveryIndexBytes` is retained as a configuration compatibility
field, not a lifetime-sized recovery allocation limit.

The bounded `loss-ledger.ctj` stores frame-checked detailed events and
unresolved retention intents. When safe compaction is possible, a redundant
CRC-protected `loss-summary.bin` is synchronized with aggregate loss counts by
category and priority before the old ledger epoch is truncated. The summary
preserves exact known aggregate counts and unknown-outcome counts. It retains
up to 64 sequence ranges and a count of compacted identity references, not an
unbounded UUID list; exact historical UUIDs are unavailable after their detail
is compacted. An unresolved retention/reclamation intent is never discarded.
If the bounded ledger cannot be compacted safely or its write/sync fails, the
operation fails closed and does not claim successful accounting.

The resource model distinguishes:

| Budget | Enforcement / contents |
|---|---|
| Settled journal (`MaxTotalBytes`) | Retained telemetry plus protected state, ledger, summary, quarantine and temporary logical file bytes; retention reserves configured ledger headroom. |
| Transient ceiling | `MaxTotalBytes + MaxSegmentBytes + MaxLossLedgerBytes`; checked before block and loss-detail writes and after recovery. |
| Protected state | Two bounded slots, configured by `MaxProtectedStateBytes`; protected state is never an eviction candidate. |
| Loss ledger and summary | Detailed ledger capped by `MaxLossLedgerBytes`; the two summary slots are fixed at 4 KiB each. |
| Temporary storage | Inventory is included and checked against `MaxTemporaryBytes` on recovery; the current journal transaction path does not create temporary copies. |
| Quarantine | Quarantined bytes and file count are inventoried and checked against `MaxQuarantineBytes` and `MaxQuarantineFiles` before moving files. |
| Segments and buffers | `MaxSegmentBytes`, `MaxSegments`, block limits and `MaxBufferedRecords` bound telemetry storage and in-memory pending data. |

These are logical-file-byte limits, not filesystem allocation or metadata
guarantees. `Stats` exposes the configured transient ceiling and maximum
observed logical bytes. Current default limits are defined by
`DefaultLocalJournalLimits` in `local_journal.go`. Filesystem allocation can
only be sampled where reliable platform support exists.

The protected allocation path still writes and synchronizes protected state
per observation. Instrumentation measures write/sync operations and application
bytes; no sequence-range reservation was introduced. See `REPORT.md` for the
measured write amplification and the reason this POC does not claim flash
endurance or embedded suitability.

## Segment framing and durability boundary

A segment holds consecutive independent `CTJ2` frames. Each frame has four
magic bytes, a uint32 payload length, CRC-32/IEEE of the payload, and the
payload. The payload is a one-byte codec-name length, codec name, and encoded
block. Recovery skips independently framed checksum/decode failures, reports
them to the loss ledger, and truncates an incomplete or unlocatable tail.
Later blocks are recovered only when the damaged frame boundary is trustworthy;
an invalid header may prevent safe salvage of following bytes. Unsupported
codec/schema references are isolated as frame faults, not silently decoded.

`BlockStore.AppendBlock` writes a frame but does **not** claim it is durable.
`Sync` requests an OS file sync and, where supported, a directory sync for new
segment entries; rotation and successful `Close` also synchronize. The Windows
directory-sync helper is a no-op, so directory-entry durability is not
established there. Host filesystem tests do not certify hardware power-loss
behavior or coordinate multiple processes. The caller must enforce a single
writer. Durable acknowledgement and reclamation behavior is an experimental
Stage 2 extension described below; schema lifecycle and production journal
integration remain deferred.

## Stage 2 synchronization and acknowledgement markers

`SynchronizeLocalJournal` flushes the local journal, selects retained
unacknowledged records in sequence order, and sends bounded sequential batches
through the existing HTTP client. Shared-metadata block batches stop at
provider/source/spatial/resolution transitions rather than relabeling records.
The wire codec is selected independently
from the journal codec; the acceptance fixture stores with
`PackedColumnarCodec{Delta:true}` and sends grouped JSON. Receiver responses
are validated per record. A successful HTTP status does not acknowledge
records absent from `accepted_sequences`; rejected and conflicted records
remain pending.

An accepted local record is represented by a 32-byte marker in the
`acknowledgements` directory: four-byte `ACK1` magic, little-endian uint64
sequence, 16 UUID bytes, and little-endian CRC-32/IEEE over the first 28 bytes.
The marker is written to a temporary file, synchronized, renamed to its
sequence-named final path, and the directory is synchronized before cleanup.
The temporary file is discarded during recovery if publication was
interrupted. Marker bytes count in the journal's logical storage inventory.

Reclamation is segment-granular: a segment is removed only after every
record in it has a matching durable acknowledgement. Partial progress is
persisted; acknowledged records in a mixed segment are excluded from later
uploads but remain physically present until that segment is wholly
acknowledged. If segment inspection detects corruption, reclamation is skipped
rather than risking an unacknowledged record. A failed or ambiguous network
request does not create an ACK marker. The receiver deduplicates identity and
content only for its in-memory process lifetime; persistent backend
idempotency, production HTTP security, scheduling, and production journal
integration remain deferred.

Acknowledgement-driven deletion is distinct from retention-policy eviction:
only fully ACKed segments qualify, and their removal does not create a loss
event. Existing priority/capacity eviction continues to use the Stage 1
intent, completion, and loss-ledger path.
