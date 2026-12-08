# C04 custom packed block format, version 1

## Scope and compatibility

Each encoded unit is one independently decodable block. The encoder emits
format version `1`, schema version `1`, dictionary ID `1`. Unknown versions,
schema IDs, dictionaries, metric IDs, quality flags, malformed lengths, invalid
values, or trailing bytes are rejected. No forward reinterpretation is
performed. CRC-32 detects accidental corruption; it is not authentication.

Maximum encoded block size is 1 MiB and maximum record count is 1024. Each
metadata string uses a uint16 byte length; dictionary strings use uint8 byte
lengths. The decoder checks all declared lengths against remaining bytes before
allocation or reading. A transport or journal boundary identifies the block;
the format also carries its own declared total length.

## Byte order and field layout

All multibyte integers and the CRC trailer are little-endian.

| Offset/order | Field | Representation |
|---|---|---|
| 0 | Magic | Four ASCII bytes `CTB1` |
| 4 | Block length | uint32, total bytes including CRC trailer |
| 8 | Format version | uint8, value 1 |
| 9 | Schema version | uint16, value 1 |
| 11 | Record count | uint16, 1..1024 |
| 13 | Dictionary ID | uint16, value 1 |
| 15 | Device ID | uint16 byte length, then UTF-8 bytes |
| next | Provider ID | uint16 byte length, then UTF-8 bytes |
| next | Source type | uint16 byte length, then UTF-8 bytes |
| next | Site ID | uint16 byte length, then UTF-8 bytes |
| next | Spatial support | uint16 byte length, then UTF-8 bytes |
| next | Temporal resolution | uint16 byte length, then UTF-8 bytes |
| next | Dictionary count | uint8, exactly 5 |
| next | Dictionary entries | For each entry: uint8 metric length, UTF-8 metric, uint8 unit length, UTF-8 unit |
| next | Records | Exactly `record_count` records using the layout below |
| final 4 bytes | Integrity | CRC-32/IEEE over every preceding block byte |

The dictionary ID 1 entries, in order, are:

| ID | Metric | Unit |
|---:|---|---|
| 1 | `soil_water_content` | `m3/m3` |
| 2 | `irrigation_depth` | `mm` |
| 3 | `evapotranspiration` | `mm` |
| 4 | `transpiration_deficit_fraction` | `1` |
| 5 | `biomass` | `t/ha` |

The mapping is embedded in the format specification and repeated in every block
as a compact dictionary. The per-block bytes are included in measured payload
size. Dictionary ID and registry distribution are not free external
assumptions.

## Record layout

Every record consists of:

1. UUID bytes: 16 bytes in RFC 4122/network byte order, retaining the UUID v4
   version and variant bits.
2. Sequence: uint64 little-endian, nonzero.
3. Timestamp Unix seconds: signed int64 little-endian.
4. Timestamp nanoseconds: uint32 little-endian, range `0..999,999,999`.
5. Original UTC offset: signed int16 minutes, range `-840..840`.
6. Metric dictionary ID: uint8, 1..5.
7. Quality ID: uint8 (`0=valid`, `1=missing`, `2=invalid`, `3=unsupported`).
8. Value kind: uint8 (`0=null`, `1=IEEE-754 binary64 follows`).
9. If value kind is 1, one little-endian IEEE-754 binary64 value.

Valid values must be finite and nonnegative. Soil water content and
transpiration deficit fraction additionally cannot exceed 1. A valid numeric
zero is encoded with value kind 1 and eight zero-value bytes; unavailable
quality states are encoded with value kind 0. The decoder rejects a null valid
value, a numeric unavailable value, NaN, infinity, and out-of-range values.
Metric ID implies the unit from dictionary 1; provider, source, site, support,
and temporal resolution are inherited from the block header.

## Boundaries and recovery

One HTTP request body is one block. The existing journal instead stores framed
JSON records, not custom blocks. The declared length must exactly equal the
received block size. The CRC is checked before decoding records. A corrupt
block is rejected as one unit; independent later blocks can still be decoded
because their boundaries are external. There is no multi-block stream
resynchronization marker.

Unknown format/schema/dictionary versions are rejected explicitly. Any field
layout or dictionary semantic change requires a new schema version. The custom
format currently has no optional extension fields and no lossy or quantized
representation.
