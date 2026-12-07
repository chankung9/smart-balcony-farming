# Suite v2 experimental formats and block-store prototype

These are experimental formats, not production selections. Suite v1 and its
results are unchanged. The six v2 codecs use the existing `Codec` interface;
they are not yet integrated with the v1 HTTP receiver or journal.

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

## Segment framing and durability boundary

A segment holds consecutive independent `CTJ2` frames. Each frame has four
magic bytes, a uint32 payload length, CRC-32/IEEE of the payload, and the
payload. The payload is a one-byte codec-name length, codec name, and encoded
block. On reopen the store checks the selected codec name, frame lengths,
checksums, and each decoded block. Invalid or incomplete data returns an
explicit error; automatic quarantine, salvage, and loss-ledger persistence are
not implemented. A valid frame length allows the framing primitive to continue
after a corrupt payload, but a damaged frame header may prevent locating later
blocks.

`BlockStore.AppendBlock` writes a frame but does **not** claim it is durable.
`Sync` requests an OS file sync; rotation and successful `Close` also sync.
The implementation does not sync directory entries, certify filesystem or
hardware power-loss behavior, or coordinate multiple processes. It bounds
block records and bytes, segment bytes and count, and total segment-file
bytes; it rejects writes when limits are reached. It does **not** implement
priority eviction, persistent device/sequence allocation, loss reporting,
acknowledgements, cleanup, automatic repair, a schema registry or the
production journal API. The caller must enforce a single writer.
