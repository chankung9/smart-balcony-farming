# Compact telemetry storage and synchronization report

## Outcome

**BLOCKED — acceptance evidence is incomplete.** The full synthetic benchmark,
resource measurements, and Go/Python regression tests ran. S03 uses calculated
journal-storage bytes for most cases; S05 does not physically journal the
largest workload; S10 does not yet demonstrate the complete schema-evolution
matrix for every candidate. These are evidence gaps, not production-readiness
claims. See [ACCEPTANCE.md](./ACCEPTANCE.md).

This experiment does not select a final format, modify T05/T06/T07/T09, change
the PostgreSQL-only Relational + JSONB direction, or implement a backend.
Logical observation, local journal, network payload, and backend persistence
remain separate boundaries.

## Method and environment

The benchmark streamed 13 requested duration/interval cases, each regular and
irregular, through C01–C04 (seven record/block forms). The fixed seed is
`20261207`, generator version `1.0.0`, and primary blocks contain 256 records.
Every candidate receives the same identity-bearing records and metadata; each
case writes a canonical SHA-256 manifest. The primary comparison is lossless
and uncompressed. The run produced 26 manifests, 182 full-matrix measurements,
24 block-size sweep rows, 42 repeated performance samples, and 7 HTTP format
measurements, covering 6,151,680 observations across the matrix.

Host: Windows 11 Pro 10.0.22631, x86-64, Intel Core i5-12400 (12 logical CPUs),
40,701 MiB visible RAM, Go 1.27.1. Direct dependencies and licenses are listed
in [DEPENDENCIES.md](./DEPENDENCIES.md). The benchmark warms all seven forms
with a one-hour dataset; performance samples are three iterations on both
regular and irregular B02 (30-day, five-minute) datasets. The 42 raw samples
are the source for the medians below. A separate instrumented run records
aggregate allocations, sampled heap, process CPU and wall time; these
measurements have distinct boundaries described below. Host timings are not
ESP32 estimates.

## Storage results

Payload bytes from the regular 365-day, one-minute B06 case (2,628,000
observations; 256-record blocks):

| Candidate form | Payload bytes | Bytes/observation |
|---|---:|---:|
| C01 JSON Lines, individual | 1,049,052,754 | 399.18 |
| C01 grouped JSON | 510,815,884 | 194.37 |
| C02 CBOR, individual | 913,538,530 | 347.62 |
| C02 CBOR, shared-metadata block | 430,130,349 | 163.67 |
| C03 Protocol Buffers, individual | 492,449,659 | 187.39 |
| C03 Protocol Buffers, shared-metadata block | 238,940,101 | 90.92 |
| C04 custom packed block | 130,031,076 | 49.48 |

C04 is 87.60% smaller than individual JSON Lines, 74.54% smaller than grouped
JSON, and 45.58% smaller than the protobuf block form for this dataset. In the
regular 365-day, 15-minute B05 case (175,200 observations), C04 is 8,669,583
bytes versus 69,899,738 bytes for JSON Lines.

The separately reported persistent local journal baseline is JSON-encoded
record content plus its length/CRC framing and protected state, identical for
all network candidates. It is an estimate, not filesystem allocation or a
custom-format journal measurement: 1,130,520,830 bytes for B06 and 75,331,013
bytes for B05. This baseline is deliberately not added to network-payload
savings or treated as a candidate wire format.

## Network and processing

The HTTP experiment batches 480 B01 observations into two initial requests and
deliberately loses one acknowledgement, then retries it once. It reports body
bytes only, excluding headers, TLS and lower layers. Including the retry
payload and retry acknowledgement, JSON Lines transfers 396,962 application
bytes and C04 transfers 53,354 bytes (86.56% fewer). The output separately
records request count, first-transfer acknowledgement bodies, retransmission
bytes and accepted logical records. All seven formats accepted the same 480
logical records. The test receiver's deduplication is process-memory only.

Median encode/decode throughput across six B02 samples per form (three
iterations for each timestamp variant):

| Form | Encode records/s | Decode records/s |
|---|---:|---:|
| C01 JSON Lines, individual | 717,809 | 112,668 |
| C01 grouped JSON | 1,032,048 | 249,647 |
| C02 CBOR, individual | 1,192,345 | 522,215 |
| C02 CBOR, block | 1,649,786 | 1,048,930 |
| C03 Protocol Buffers, individual | 1,179,846 | 1,060,982 |
| C03 Protocol Buffers, block | 1,578,518 | 1,464,835 |
| C04 custom packed block | 1,617,055 | 931,833 |

Repeated raw samples are retained in `results/performance_repeats.jsonl`.
Rates are Go-host measurements from a single host/run, not confidence
intervals. Aggregate allocated bytes are also reported there.

### Instrumented resource evidence

The opt-in test warms each form, then separately runs three iterations for each
regular/irregular B02 input (42 measurements). `results/resource_evidence.json`
contains every observation, iteration, wall time, process CPU time, aggregate
allocated bytes, observed heap peaks and sample count. Each run samples
`runtime.MemStats.HeapAlloc` and `/gc/heap/live:bytes` nominally every 1 ms,
including start/end samples. HeapAlloc includes objects not yet collected;
the GC metric is the last completed collection's live heap. Both reported
maxima are sampled observations, not exact continuous peak live memory.

CPU is the Windows `GetProcessTimes` kernel-plus-user process-time delta, not
wall time. It includes the sampler, runtime and all other goroutines, and has
coarse accounting: some short samples recorded zero, so they cannot resolve
small CPU differences. An independent PowerShell CPU-bound-loop check reported
0.250 process CPU seconds over 2.009 wall seconds on this shared host; these
numbers should not be interpreted as dedicated-host utilization. Wall time
spans the full `RunBenchmark` call and
sampler, including dataset generation and journal-size calculation, not just
codec work. Aggregate allocations come from the harness's MemStats interval
and include generation, framing and instrumentation allocations. Sampling
introduces overhead; do not compare these timings as uninstrumented codec
performance or as ESP32 measurements.

Ranges across six runs per form (MiB = 1,048,576 bytes; seconds):

| Form | Wall s | CPU s | Sampled HeapAlloc MiB | Sampled GC live MiB | Allocated MiB |
|---|---:|---:|---:|---:|---:|
| JSON Lines | 0.682–0.792 | 0.063–0.219 | 3.63–6.99 | 0.67–4.07 | 308.00–310.67 |
| Grouped JSON | 0.430–0.508 | 0.031–0.141 | 3.67–6.89 | 0.88–4.23 | 239.19–243.15 |
| CBOR record | 0.300–0.317 | 0.031–0.063 | 3.67–3.70 | 0.74–0.85 | 127.49–129.76 |
| CBOR block | 0.256–0.265 | 0.000–0.078 | 3.72–5.28 | 0.85–3.00 | 135.53–138.43 |
| Protobuf record | 0.253–0.315 | 0.000–0.078 | 3.69–6.28 | 0.68–3.47 | 125.92–133.07 |
| Protobuf block | 0.244–0.290 | 0.016–0.078 | 3.66–8.40 | 0.84–4.94 | 151.35–160.02 |
| Custom block | 0.235–0.251 | 0.016–0.063 | 3.68–3.90 | 0.72–1.11 | 113.36–115.09 |

## Fidelity, reliability, and implementation evidence

All 182 full-matrix rows, all 24 block-sweep rows, and all 42 performance
samples report lossless round-trip equivalence. The generator covers five
existing metrics, regular/irregular timestamps, valid/missing/invalid/
unsupported quality, valid zero versus null, identity, provenance and
deterministic checksums. Codec tests cover schema versions, unknown fields and
metrics, malformed/corrupt input, and unsupported dictionaries.

The per-record segmented journal persists device identity and sequence state,
uses CRC framing, isolates corrupt segments, enforces capacity/priority
retention, reports losses, and removes only acknowledged records. HTTP tests
exercise retries with stable record IDs, duplicates, partial acknowledgements,
out-of-order records, unsupported versions, malformed/oversized payloads, and
bounded headers. The adjacent closed-loop test injects capacity/write errors,
corruption, outage and timeout/retry failures while asserting local policy,
safety and actuator execution continue.

### Physical offline journal

On NTFS with 4,096-byte clusters and 36,605,743,104 bytes free at preflight,
the one-day, one-minute B01 test wrote 7,200 observations into 7,200 actual
segment files. An 8 MiB journal cap and a 7,200-record input cap bounded the
test. The files contained 3,077,506 logical bytes including state; Windows
reported 3,104,792 allocated file bytes. Allocation excludes directory/MFT
and other filesystem metadata and is not a measurement of total volume space.
Enqueue took 12.445 seconds (578.5 records/s); a restart scan took 0.292
seconds.

Reopening with a 512 KiB journal cap retained 1,227 entries and reported
5,973 capacity losses in priority/sequence order, with record IDs verified
against the originals. All 100 designated high-priority records survived.
Another 500 enqueues under pressure produced 499 additional reported losses.
The cap held, and device identity, every initially recovered record ID, and
sequence continuation through another restart were checked. Raw measurements
are in `results/journal_evidence.json`. The `journal_content_bytes_after_reduction`
value in that file is recorded after the additional pressure, while
`retained_after_reduction` is from immediately after capacity reduction.

The separate 30-day, five-minute B02 test wrote and recovered all 43,200
records in 43,200 segments under a 32 MiB journal cap. It reported no losses;
all record IDs and sequences survived restart, and the next sequence was
43,201. Files totaled 18,504,633 logical bytes and 18,650,288 allocated file
bytes under the same metadata exclusion. Enqueue took 78.388 seconds
(551.1 records/s); the restart scan took 3.276 seconds. The complete Go test
including file enumeration and temporary-directory cleanup took 297.19 seconds.
The test was capped at 43,201 segments after the continuity check, and
preflight showed 36,499,603,456 bytes free; a one-cluster-per-file planning
estimate for 43,202 files was 176,955,392 bytes. Raw measurements are in
`results/journal_month_evidence.json`.

The largest B06 case would require 2,628,000 segment files. A one-cluster-per-
file estimate alone is 10,764,288,000 bytes, excluding metadata and temporary
files; this is a conservative planning estimate, not measured allocation.
Creating that many filesystem entries on this shared host was not within the
test's explicit resource envelope. Thus B06 physical retention/recovery and
the actual upper filesystem limit remain **unverified**, not a failed
benchmark and not a passed case. The generator and journal keep memory bounded
in these experiments by the explicitly capped input/retained entries; the
journal's in-memory entries and loss list grow with retained entries and losses
and are not proven bounded for arbitrary operation.

Go checks passed in the telemetry, closed-loop, container-water-balance, and
virtual-device modules. Ten Python adapter tests passed with an isolated Python
3.12.8 interpreter. Protoc 29.3 and protoc-gen-go 1.36.6 generated types in an
isolated temporary directory; generated record and block types exchanged
payloads with the existing `protowire` codec in both directions. The generated
files were cleaned up and were not committed.

## Portability, complexity, and limitations

- JSON is easiest to inspect and evolve; it has the largest uncompressed
  payloads in this dataset.
- CBOR and Protocol Buffers use established libraries and reduce payload
  size; block forms amortize repeated metadata. Their schema/version and
  decoder behavior still require explicit governance.
- C04 has the smallest measured payload, but introduces a custom parser,
  field dictionary, versioning and corruption-compatibility burden. Its size
  result applies only to the documented fixed experimental schema.
- The formats are Go-host implementations. No firmware, ESP32 memory/CPU,
  flash endurance, power-loss, physical radio, or hardware durability
  validation was performed.
- Each journal segment contains one entry. The physical journal tests use
  explicit file and capacity limits; the B06 codec benchmark streams records
  and computes a journal-content estimate but does not write millions of
  entries.
- HTTP acknowledgements are process-memory acceptance, not durable remote
  persistence. The receiver is intentionally test-only, with bounded payload,
  header, batch and acceptance limits and no production authentication/TLS.
- The measured network byte boundary excludes protocol headers, TLS and lower
  layers; compression was not tested.

## Decision implications (advisory only)

- **T05 — Message identity:** durable node identity, per-device sequence and
  stable per-record UUIDs survive retry/regrouping in the POC. Decide final
  identity/idempotency and backend durability separately; the test receiver's
  in-memory set is not proof of durable idempotency.
- **T06 — Offline storage:** the segmented journal demonstrates bounded
  retention, restart recovery and explicit losses on host fixtures. Resolve
  storage sizing, physical format, hardware fault behavior and long-run
  accumulation before adopting it.
- **T07 — Synchronization:** the experiment demonstrates bounded HTTP batches,
  stable-identity retries and record-level partial acknowledgements. Production
  protocol, backoff policy, durable acknowledgement and hybrid scheduling
  remain owner decisions.
- **T09 — Database schema:** no backend or database changes were made. Preserve
  PostgreSQL-only Relational + JSONB; do not infer a row-model change from
  serialization byte counts.

The results justify further review of standard block formats and the custom
format as a size-bound, not a final winner. A selection would trade inspectable
schemas and ecosystem maturity against payload size and parser complexity and
requires explicit Project Owner approval. T05, T06, T07 and T09 remain
unchanged.

## Reproduction and artifacts

From this directory:

```powershell
go test -count=1 ./...
go vet ./...
go run ./cmd/telemetry bench -out results -block-size 256
```

See `results/benchmark_summary.csv` for comparison rows,
`results/benchmark_raw.jsonl` for raw measurements,
`results/manifests/` and `results/environment.json` for checksums/runtime,
`results/block_size_sweep.jsonl` for block sizes,
`results/performance_repeats.jsonl` for repeats, and
`results/network_results.jsonl` for synchronization bytes. The custom layout
is specified in [FORMAT_CUSTOM.md](./FORMAT_CUSTOM.md); protobuf schema and
code-generation instructions are in `proto/telemetry.proto` and `README.md`.
