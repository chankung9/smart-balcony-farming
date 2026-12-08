# Compact Telemetry POC — Final Evaluation

**Stage 4 status: READY FOR PM REVIEW.** This report recommends a direction
for the next prototype; it does not select a production format, finalize T05,
T06, T07, or T09, close Issue #13, or authorize Phase 6 implementation.
Historical S01–S12 statuses remain unchanged.

## 1. Executive summary

The evidence supports a schema-based columnar local layout, with R06
delta/compact-quality encoding as the leading local-storage prototype
candidate. A targeted equal-cohort `LocalJournal` comparison reduced complete
logical journal bytes versus R01 by 49.23% for a one-day cohort and 83.25% for
a 30-day cohort. The shorter cohort's fixed protected-state and loss-summary
overhead materially reduces the apparent codec saving.

R03 CBOR is the preferred standard-binary wire candidate to evaluate next.
R06 is smaller, but introduces custom decoder and maintenance responsibility.
The already-tested grouped-JSON wire path remains the fallback until a CBOR
wire path is exercised through the accepted synchronization behavior.

Stable per-record identity, persistent sequence state, bounded HTTP batches,
record-level acknowledgements, retry, and segment-safe reclamation are
supported at the POC boundary. The receiver's deduplication is in-memory only.
None of these results establish ESP32 suitability, physical safety, or
production backend guarantees.

## 2. Original POC hypotheses

| ID | Conclusion | Evidence, boundary, and limitation |
|---|---|---|
| **H01 — compact layout/binary reduces size** | **SUPPORTED** | The equal-cohort complete-journal experiment and 26-variant R01–R06 block-store matrix show substantial reductions for the measured host workloads; details are in [targeted-journal-comparison.json](./results/v2/stage4/targeted-journal-comparison.json) and the [R matrix](./results/v2/matrix/). Only two regular 15-minute cohorts received the new equal-cohort journal comparison. Network evidence is application-payload evidence, not complete HTTP/TLS traffic. |
| **H02 — bounded offline retention** | **SUPPORTED** | Stage 1 exercised bounded priority retention, explicit rejection/loss accounting, and restart recovery; SY02 retained records with the receiver unavailable; IN02 retained 481 records within configured limits. No fixed offline duration or production capacity is established. See [Stage 1 retention](./results/v2/stage1/remediation/physical-retention.json), [Stage 2 results](./results/v2/stage2/summary.json), and [Stage 3 results](./results/v2/stage3/summary.json). |
| **H03 — reconnect synchronizes retained data** | **SUPPORTED** | SY03 and IN04 synchronized retained records after connectivity returned; IN04 preserved the original 481 identities/content and reclaimed acknowledged segments. This is sequential synchronization against a test-only receiver. |
| **H04 — retries/duplicates avoid repeated logical ingestion** | **SUPPORTED, within receiver boundary** | `TestSyncLocalJournalSY04LostAckRetryAndContentConflict` resent the same payload after a lost ACK; the receiver counted three logical records, not six, and rejected changed content under an existing identity. Deduplication is process-lifetime only, not a durable backend guarantee. |
| **H05 — local watering/safety continue through telemetry failures** | **SUPPORTED, in logical simulation** | IN02/IN04 continued baseline-identical control through network failures; IN03 continued through actual journal capacity rejection, and its additional safety probe rejected all eight unsafe commands. This does not establish real-time scheduling or hardware safety. |
| **H06 — evidence supports a next-phase recommendation** | **SUPPORTED, for a prototype direction** | The six-candidate evidence, focused complete-journal comparison, accepted sync behavior, and closed-loop integration support provisional R06-local/R03-wire prototype recommendations. Owner approval is still required; this is not a production selection. |

## 3. Methods and evidence inventory

Results from different revisions and measurement boundaries are not combined
as if they were one benchmark:

| Evidence | Revision / scope | Use and boundary |
|---|---|---|
| Historical suite v1 | Issue history records the original C01–C04 implementation at `1e540f4f3fe05bf0787d361511e84998ec50ab13` and later review at `94f0b914ec82af40852bf097c20c98cbc2c2521f`; artifacts at `results/`, including [`benchmark_summary.csv`](./results/benchmark_summary.csv), [`benchmark_raw.jsonl`](./results/benchmark_raw.jsonl), [`performance_repeats.jsonl`](./results/performance_repeats.jsonl), and [`network_results.jsonl`](./results/network_results.jsonl). These are suite-history references; this report does not infer a per-result tested SHA. | Reused for historical format encode/decode, payload, request-count, and repeated B02 timing context. C01–C04 labels are not interchangeable with R01–R06. HTTP headers, TLS, and lower-layer traffic were excluded. |
| Revised R suite | 26 canonical variants × six R candidates = 156 physical block-store results under [`results/v2/matrix/`](./results/v2/matrix/); both B06 regular and irregular artifacts are present. The manifests record generator 1.0.0, seed `20261207`, configuration, and input checksum; the matrix/block-store artifacts do **not** record a source commit. Stage 1 targeted-completion evidence says the historical matrix was not rerun. | Physical block/segment file bytes and allocation for the candidate matrix. These are not complete `LocalJournal` totals and do not include protected state, loss accounting, ACK markers, or retention. |
| Stage 1 journal | Owner-accepted at `b34d316d15dacb8401f25f5eb872a687ca5ac57e`; [`local-journal-physical.json`](./results/v2/stage1/local-journal-physical.json), [`physical-retention.json`](./results/v2/stage1/remediation/physical-retention.json), and [J01–J16 evidence](./results/v2/stage1/targeted-completion/). The targeted-completion summary records starting commit `54fa64bd2a6cced6699826990eba48d743d80343` and approved main, but neither it nor the physical files identifies the physical tests' exact source commit. | R06 physical journal/recovery and bounded-retention evidence, plus R01 retention evidence. The reported retention cohorts differ; those results are not a fair equal-cohort codec comparison. J01–J16 passed in the accepted targeted completion. Earlier pre-remediation validation-closure gaps remain historical and are not represented as the final accepted Stage 1 status. |
| Stage 2 | Accepted at `2947f878f0a7e0dea9857d4978b3685c769b7315`; [summary](./results/v2/stage2/summary.json) and [execution](./results/v2/stage2/execution.txt). | SY01–SY06 exercised the actual journal and HTTP synchronizer with R06 storage and grouped-JSON wire encoding. |
| Stage 3 | Accepted at `9ebeaa0d312dc5fca8390aa57caa69b07bba818f`; [summary](./results/v2/stage3/summary.json) and [execution](./results/v2/stage3/execution.txt). | IN01–IN04 reused the existing control simulation and demonstrated logical control continuity through storage/network failures. |
| Stage 4 targeted comparison | This evaluation; [targeted-journal-comparison.json](./results/v2/stage4/targeted-journal-comparison.json). | One run per candidate for equal canonical B01-1d-15m (480 observations) and B02-30d-15m (14,400 observations) cohorts. R01, R02, R03, and R06 use the actual `LocalJournal`, P3 priority, no eviction, explicit flush, close/reopen, and exact observation/identity checks. Windows allocated bytes are per-file measurements and exclude directory/filesystem metadata. Timings are single-run descriptions, not performance distributions. |

The Stage 4 host was Windows/amd64 with Go 1.27.1. The target comparison
records canonical observation SHA-256 values, limits, physical/logical byte
categories, file and segment counts, and append/flush/reopen/scan timings.
The complete machine-readable Stage 4 summary and exact execution record are
in [`results/v2/stage4/summary.json`](./results/v2/stage4/summary.json) and
[`results/v2/stage4/execution.txt`](./results/v2/stage4/execution.txt).

## 4. Storage and wire-format comparison

### Revised R01–R06 physical block-store results

The following B06 figures are physical block-store file bytes for 2,628,000
records per variant. Each cell is **logical / Windows allocated bytes**.
Allocated bytes exclude filesystem metadata. These are not complete-journal
measurements.

| Candidate | Layout / encoding | B06 regular (logical / allocated B) | B06 irregular (logical / allocated B) |
|---|---|---:|---:|
| R01 | Individual JSON Lines | 1,052,656,120 / 1,054,461,952 | 1,078,646,615 / 1,081,901,056 |
| R02 | Shared-metadata positional/columnar JSON | 243,636,722 / 244,289,536 | 269,627,217 / 270,462,976 |
| R03 | Shared-metadata columnar CBOR | 210,776,650 / 210,944,000 | 239,395,135 / 239,734,784 |
| R04 | Schema-based Protocol Buffers | 218,567,023 / 219,197,440 | 244,557,518 / 245,182,464 |
| R05 | Fixed-width custom columnar binary | 208,443,642 / 208,592,896 | 234,434,137 / 234,536,960 |
| R06 | Delta/compact-quality custom columnar binary | 153,980,375 / 154,177,536 | 154,134,834 / 154,177,536 |

R06 is the smallest measured R block store in both B06 variants. R03 is the
smaller standard-binary candidate than R04 in the selected B01/B02 block-store
cases and B06 regular/irregular results, so it was selected for the targeted
complete-journal comparison. R05 is a useful fixed-width custom control, but
R06 is smaller in the measured matrix.

### Equal-cohort complete-LocalJournal comparison

| Workload | Candidate | Encoded payload B | Telemetry / total logical B | Filesystem allocated B | Append / reopen+scan seconds |
|---|---|---:|---:|---:|---:|
| B01, 1 day, 15 min | R01 | 190,652 | 190,694 / 329,958 | 331,776 | 0.8751 / 0.0567 |
|  | R02 | 42,434 | 42,492 / 181,756 | 184,320 | 0.3461 / 0.0249 |
|  | R03 | 37,240 | 37,298 / 176,562 | 180,224 | 0.3526 / 0.0209 |
|  | R06 | 28,200 | 28,260 / 167,524 | 167,936 | 0.3107 / 0.0240 |
| B02, 30 days, 15 min | R01 | 5,747,709 | 5,748,906 / 5,888,170 | 5,906,432 | 16.3297 / 0.6204 |
|  | R02 | 1,300,142 | 1,301,795 / 1,441,059 | 1,445,888 | 8.7253 / 0.1221 |
|  | R03 | 1,125,451 | 1,127,104 / 1,266,368 | 1,269,760 | 8.3151 / 0.0830 |
|  | R06 | 845,133 | 846,843 / 986,107 | 987,136 | 8.8469 / 0.0766 |

All eight journals retained every record, with zero evictions or rejections;
identity, sequence, ordering, and observation content matched after restart.
Each total includes 131,072 protected-state bytes and an 8,192-byte loss
summary; loss ledger and ACK bytes were zero. Telemetry bytes include encoded
payload, framing, and codec identifiers. R06 reduced total logical bytes
against R01 by **49.23%** for B01 and **83.25%** for B02. Against R03, R06
reduced total logical bytes by **5.12%** and **22.13%**, respectively. The
single-run timings are included for reproducibility, not as statistically
reliable speed rankings.

This comparison separates the effects: R01→R02 (shared metadata/layout) cut
complete logical journal bytes by 44.92% for B01 and 75.53% for B02; R02→R03
(binary CBOR) cut them by 2.86% and 12.12%; R03→R06 (custom delta/quality
encoding) cut them by 5.12% and 22.13%. Therefore shared metadata and
columnar layout provide most of the measured savings versus per-record JSON;
binary encoding and custom delta coding add further workload-dependent gains.

### Candidate trade-offs

| Candidate | Fidelity / efficiency | Complexity, dependency, and interoperability |
|---|---|---|
| R01 JSONL | Exact, inspectable baseline; repeats field and metadata text. | Simplest debugging/interchange; standard library; largest measured files. |
| R02 columnar JSON | Lossless; removes repeated keys/shared metadata while retaining JSON text. | Standard library and inspectable, but positional schema/order is part of decoding. A useful layout control. |
| R03 columnar CBOR | Lossless; smaller than R02 in the measured workloads. | Standard binary representation; pinned `fxamacker/cbor/v2` v2.7.0 (MIT) and `x448/float16` v0.8.4 (MIT). Requires an agreed schema and decoder. |
| R04 Protocol Buffers | Lossless versioned schema and binary encoding; not the smallest R block-store candidate measured. | Strong schema/tooling ecosystem, but `.proto` evolution and generated-code/toolchain workflow add maintenance. Pinned protobuf v1.36.6 is BSD-3-Clause; generation uses protoc 29.3 and protoc-gen-go v1.36.6. |
| R05 fixed custom binary | Lossless fixed-width columns; compact, but larger than R06 in the measured matrix. | No external codec dependency; custom parser, format-version, integrity, and compatibility ownership remain. |
| R06 delta custom binary | Lossless sequence/timestamp deltas and packed quality states; smallest measured R candidate. | No external codec dependency, but highest custom-format maintenance burden, including varint, fallback, bounds, and schema compatibility. |

All six revised codecs have round-trip/rejection evidence for the supported
contract; that does not constitute the full historical schema-evolution
matrix. The R01–R06 block-store matrix provides single physical append/recovery
timings, not codec-only encode/decode distributions. Historical suite-v1
C01–C04 encode/decode and network evidence is cited separately above and is
not relabeled as R01–R06 performance. Network payload measurements exclude
HTTP headers, TLS, retransmission lower layers, and complete link traffic;
Stage 2's end-to-end reliability evidence uses grouped JSON, not a comparative
R03/R06 wire-sync benchmark.

#### Historical suite-v1 block encoding and processing

These are one summary row per format/workload from
[`benchmark_summary.csv`](./results/benchmark_summary.csv), not repeated
trial distributions. The separate repeated samples in
[`performance_repeats.jsonl`](./results/performance_repeats.jsonl) cover B02,
not the B01/B06 rows below. C01 JSON Lines individual records are not a block
form; C01 grouped JSON is shown as its shared-metadata control.

| Historical format/form | B01 payload / encode / decode | B06 payload / encode / decode |
|---|---:|---:|
| C01 grouped JSON block | 1,379,878 B / 12.0617 ms / 28.3023 ms | 510,815,884 B / 2,703.3753 ms / 11,942.0188 ms |
| C02 CBOR block | 1,164,309 B / 4.9968 ms / 4.9991 ms | 430,130,349 B / 1,540.8041 ms / 2,972.8339 ms |
| C03 Protocol Buffers block | 646,014 B / 6.0935 ms / 6.5002 ms | 238,940,101 B / 1,730.9651 ms / 1,882.0210 ms |
| C04 custom packed block | 356,482 B / 5.5019 ms / 4.6737 ms | 130,031,076 B / 1,579.4041 ms / 2,581.4788 ms |

B01 here is 7,200 observations and B06 is 2,628,000 observations. These
C01–C04 payload and timing results are historical suite-v1 measurements and
must not be treated as R01–R06 LocalJournal timings.

#### Historical suite-v1 network request bodies

The [`network_results.jsonl`](./results/network_results.jsonl) B01-1d-15m
regular run used 480 observations, two batches (256-record maximum), and
three HTTP requests per format, including the deliberate lost-ACK retry.
`serialized_payload_bytes` and `acknowledgement_body_bytes` are cumulative
across those requests; the retransmission-specific fields are subsets and
must not be added again.

| Wire format | Payload bytes (including retry) | ACK body bytes (including retry) | Total application-layer body bytes |
|---|---:|---:|---:|
| JSON Lines | 291,329 | 3,216 | 294,545 |
| Grouped JSON | 139,895 | 3,216 | 143,111 |
| CBOR record | 254,493 | 3,216 | 257,709 |
| CBOR block | 118,409 | 3,216 | 121,625 |
| Protocol Buffers record | 137,494 | 3,216 | 140,710 |
| Protocol Buffers block | 65,780 | 3,216 | 68,996 |
| Custom packed block | 36,417 | 3,216 | 39,633 |

These are historical C01–C04 network forms, not R01–R06 integration results.
The custom packed block is the smallest measured body in this run, but
HTTP headers, TLS, and lower-layer traffic were excluded. The format-specific
retry and ACK body counters are in the raw JSONL artifact.

## 5. Journal and synchronization findings

Stage 1 demonstrates CRC-framed segmented storage, restart recovery, bounded
priority retention, explicit rejection/loss reporting, protected identity and
sequence state, and host-level failure/recovery behavior. At the configured
320 KiB pressure limit, the R06 30-day uniform-priority workload retained 640
of 43,200 generated records while explicitly accounting for evictions and
rejections; the separate R01 30-day workload retained a different cohort.
Those are capacity-pressure results, not equal-cohort codec savings.

Protected-state work amplification is material to embedded evaluation. In the
Stage 1 R06 30-day workload, telemetry bytes written were 80,381 while
protected-state bytes written were 52,538,196 across 43,878 protected-state
write/sync operations. This is application I/O, not physical flash wear.
Per-observation protected-state persistence remains; sequence-range
reservation was not implemented or benchmarked.

Stage 2 and Stage 3 establish the following tested synchronization behavior:

- Stable per-record UUID and persistent device sequence survive journal
  restart; a block ID alone is not the identity.
- Bounded sequential HTTP uploads support reconnect, lost-ACK retry,
  conflict detection, per-record acknowledgements, and partial ACK.
- Each ACK is represented by a 32-byte local marker and persisted before
  reclamation. A segment is reclaimed only when every record is acknowledged;
  mixed segments preserve unacknowledged records.
- SY04 proves duplicate suppression only within the in-memory receiver's
  lifetime. The production backend has no demonstrated durable idempotency
  transaction or authentication/TLS behavior.
- Stage 3 used up to 64 records per batch and deterministic logical
  synchronization checkpoints; no background worker or real-time scheduling
  guarantee was tested.

## 6. Closed-loop integration findings

The accepted IN01–IN04 harness reused the existing five-day, 480-step
simulation and compared each scenario with its deterministic baseline. Each
scenario retained the same one watering event, 1.2 L actual delivery, zero
regular-run safety rejections, zero water-balance residual, and final VWC
`0.37000000000000854`.

IN02 recorded four synchronization failures while retaining 481 records
within 169,017 of 67,108,864 configured logical bytes. IN03 surfaced 475
actual journal capacity rejections and still matched baseline control; an
additional eight-step probe safety-rejected eight overlong commands without
actuator execution. IN04 recovered and acknowledged all 481 original
identities/content after two offline failures. This proves logical simulation
independence, not concurrent scheduling, physical safety, or real-time
embedded behavior.

## 7. Recommended prototype architecture

### A. Local storage

Carry forward the owner-approved **schema-based columnar layout + block-based
append-only journal + pluggable codec** direction. For the next prototype,
use **R06 as the local codec candidate**, with explicit format/schema IDs,
bounded independently framed blocks/segments, CRC integrity checks, original
binary64 values, exact timestamp/sequence fallback, and explicit quality/null
semantics. Retain the persistent device UUID and sequence, protected
configuration/policy state, priority lanes, bounded capacity, loss ledger, and
restart recovery semantics.

This is a prototype recommendation only. The existing per-observation
protected-state writes, host-only filesystem semantics, and lack of endurance
or hardware power-loss tests prevent a production embedded-storage claim.
Keep limits tunable and retain R03/R02 as simpler alternatives.

### B. Wire encoding

For the next binary-wire prototype, prefer **R03 CBOR**: it is the leading
measured standard-binary size candidate, is smaller than R04 in the selected
block-store comparisons, and avoids making the wire decoder a new custom
format. Keep the accepted **grouped-JSON** path as the current tested fallback.
Use a bounded batch, explicit format/schema identifiers, and per-record
identity/acknowledgement; serialize normalized observations independently of
the local storage codec. Do not send opaque journal blocks or use a block ID
as a substitute for record IDs.

R03 wire synchronization has not passed the full SY01–SY06 receiver behavior
matrix. Any switch from grouped JSON is contingent on separate Phase 6
interoperability and reliability validation and Owner approval.

### C. Synchronization

Retain the demonstrated HTTP-first, sequential, bounded-batch approach:
stable record identity, persistent sequence, at-least-once retry of retained
unconfirmed records, per-record ACK persistence, and reclamation only after
the containing segment is fully acknowledged. Keep conflict detection and
out-of-order ingestion explicit. Phase 6 must add durable backend-side
idempotency and validate transaction/ACK behavior across backend restarts;
the test receiver does not establish those guarantees.

### D. Embedded portability

Reasonable concepts to carry forward are codec replaceability, fixed upper
bounds, explicit framing/versioning, bounded recovery, CRC-based corruption
detection, stable record identity, explicit quality states, and keeping local
control independent from telemetry.

Hardware-specific work remains open: available RAM and flash, filesystem
allocation and semantics, write amplification/endurance, power-loss
atomicity, maximum block/recovery latency, codec-library availability, and
control-loop scheduling under concurrent I/O. Go-host test results do not
establish that this Go implementation or any codec runs within ESP32
constraints. No hardware, endurance, or power-loss test was performed.

## 8. Alternatives and trade-offs

- **R02 positional JSON** is the lowest-dependency compact-layout fallback
  and separates layout savings from binary encoding; it is larger than R03
  and couples positional order to the schema.
- **R03 CBOR** is the preferred standard-binary wire candidate; it is not as
  small as R06 and still needs schema/version agreement.
- **R04 Protocol Buffers** offers generated schema tooling and broad
  interoperability, but was larger than R03 in the selected physical cases
  and adds a code-generation/schema-evolution workflow.
- **R05 fixed custom binary** reduces repeated field text but did not match
  R06's measured size; it still requires project-owned decoding.
- **R06 custom delta** is the best measured local-size candidate, but it
  increases parser, compatibility, and long-term maintenance ownership.
- **Grouped JSON for both storage and wire** remains the simplest integrated
  fallback, but gives up most of the compact representation's measured
  savings. Do not force one codec to serve both boundaries.

## 9. Phase 6 decision impact

| Decision | Existing approved direction | Evidence and recommendation for next decision | Uncertainty / Owner approval |
|---|---|---|---|
| **T05 — Message Identity** | UUID v4 plus persistent device identity/sequence is the experimental reference; no production strategy is finalized. | Keep identity per logical observation, preserve sequence across restart, and ACK records individually. Stage 2 covers lost ACK, retry, conflict, partial ACK, and restart. Never rely on block identity alone. | Durable backend deduplication, key/unique-constraint choice, and sequence-gap policy remain untested. Owner approval required. |
| **T06 — Offline Storage** | The owner-approved architecture direction is schema-based columnar storage with a block-based append-only journal and pluggable codec. | R06 is the leading next local prototype candidate; R02/R03 are controls. Stage 1 confirms bounded retention/recovery at host POC level, and the targeted journal comparison measures equal cohorts. | Protected-state write amplification, schema lifecycle, flash endurance, and hardware recovery remain unresolved. Owner must decide whether to carry R06 into a further prototype. |
| **T07 — Synchronization** | HTTP-first, independent storage/wire formats; PostgreSQL backend direction is unchanged. | Preserve bounded batches, stable IDs, record-level ACKs, retry, conflict reporting, and ACK-before-reclamation. Prefer R03 as the next binary-wire candidate; grouped JSON remains the tested fallback. | R03 end-to-end SY coverage, production security, durable server ACK/idempotency, and backoff behavior require Owner-approved Phase 6 design/testing. |
| **T09 — Database Schema** | Finalization remains deferred; PostgreSQL-only and Relational + JSONB remain approved. | Ingest normalized observations and record identity/sequence at a decoder boundary; preserve observation and ingestion time separately; use backend idempotency constraints/transactions without mirroring compact node blocks. | No database schema or production ingestion transaction was tested. Owner approval is required; this POC does not finalize T09. |

T01–T04 and T08 are unchanged; T10–T14 remain outside this assignment.

## 10. Known limitations and unresolved defects

No unresolved correctness defect was found that invalidates the six scoped
hypotheses. Important limits:

- The new complete-journal comparison is only two regular 15-minute
  workloads, four candidates, one run per pair, one Windows host, and no
  retention pressure. It does not establish irregular-cohort complete
  journals or timing distributions.
- The Stage 4 measurement contains no network request, ACK, TLS, HTTP header,
  or lower-layer bytes. The historical network receiver is test-only.
- Receiver deduplication is process-lifetime only; backend durability,
  credentials, authentication, TLS, and production scheduling are untested.
- Windows allocated sizes omit directory/MFT and filesystem metadata.
- Host tests do not establish ESP32 RAM/flash suitability, hardware safety,
  flash endurance, power-loss recovery, or real-time scheduling.
- Historical S01–S12 statuses remain as recorded in [ACCEPTANCE.md](./ACCEPTANCE.md);
  revised Stage 4 conclusions do not promote them.

## 11. Deferred production and hardware work

Production journal/codec selection, protected-state write-amplification
optimization, schema registry/migration, durable backend idempotency,
production HTTP security, ESP32 firmware, hardware integration, endurance and
power-loss testing, physical safety, fleet management, and Phase 6
implementation are deferred. They are not Stage 4 blockers.

## 12. Reproduction and evidence references

From `experiments/compact-telemetry-poc`, reproduce the targeted experiment:

```powershell
$env:TELEMETRY_V2_STAGE4_EVIDENCE='results\v2\stage4\targeted-journal-comparison.json'
go test -count=1 -run '^TestStage4TargetedJournalComparison$' -v .
Remove-Item Env:\TELEMETRY_V2_STAGE4_EVIDENCE
```

The Stage 4-specific Go validation commands were `go test -count=1 ./...`
and `go vet ./...` in this module. Exact results, the targeted command, and
the superseded initial measurement iteration are recorded in
[`results/v2/stage4/execution.txt`](./results/v2/stage4/execution.txt).

Historical Stage 1–3 commands were **not rerun as Stage 4 tests**. Reuse
their accepted evidence in `results/v2/stage1/`, `results/v2/stage2/`, and
`results/v2/stage3/`; the precise Stage 2 and Stage 3 execution outputs remain
in their respective `execution.txt` files.

## 13. Remaining Owner decisions

Review the R06-local and R03-wire prototype recommendations; decide whether
they should inform T05–T07 and T09 planning; and decide the next approved
Phase 6 task and validation boundary. This report does not select a production
format, finalize T09, implement Phase 6, or declare Issue #13 complete.
