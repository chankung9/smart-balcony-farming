# Stage 2–3 Backend Data and Autonomous Virtual Node

## Scope and boundaries

Stage 2 adds authenticated grouped-JSON ingestion, durable per-message
idempotency, observation/event history, immutable policy/configuration versions,
desired state, reported state, and latest-observation lookup. Stage 3 adds the
runnable Go virtual node, local control loop, R06-backed offline journal, and
HTTP synchronization. Local policy evaluation, safety checks, water-balance
simulation, and actuator simulation do not depend on backend availability.
This does not implement a dashboard, physical hardware, firmware, or the Stage 5
480-step acceptance suite.

## Device API

All versioned operations use `X-API-Versions: 1`; URL paths are unversioned.
Device operations use the registered device bearer token:

- `POST /devices/me/telemetry` accepts `{"messages":[...]}` (up to 128
  messages). Each message has a UUIDv4 identity, device identity, persistent
  sequence, type, sent time, and observations and/or events.
- The HTTP 200 response contains a status for every message:
  `accepted`, `duplicate`, `retryable`, `rejected`, or `conflict`. Accepted and
  duplicate mean the PostgreSQL transaction committed. A changed canonical
  payload for an existing `(device_id, message_id)` conflicts.
- `GET /devices/me/observations/latest` returns the deterministic latest value
  for each sensor source and metric. Delayed observations remain in history but
  cannot move the latest result backward.
- `GET /devices/me/desired-state` fetches the latest full policy/configuration
  snapshot. `POST /devices/me/reported-state` submits the actual active
  versions.

The Stage 4 administrator session protects management APIs, including
`PUT /management/devices/{deviceID}/desired-state` and
`GET /management/devices/{deviceID}/reported-state`. Device operations retain
separate bearer authentication. Policy and configuration snapshots, desired
revisions, and reported-state history are append-only;
publication creates new monotonically versioned snapshots rather than edits.
Reported-state queries order by desired revision before ingestion time so a
stale report cannot replace a newer active revision.

## Database

Run versioned migrations explicitly; backend startup never migrates:

```powershell
go run ./cmd/migrate up
go run ./cmd/migrate status
```

Migration 002 adds version sequences, payload-hash/sequence constraints, lookup
indexes, and immutability triggers. Each message's idempotency row and all
observations/events are inserted in one PostgreSQL transaction. Conflicts and
retryable database failures are never acknowledged as committed data.

## Virtual node

Register a device through the protected management endpoint, then set
`BACKEND_URL`, `DEVICE_ID`, and `DEVICE_TOKEN` in the environment. The plaintext
device token is not written to the node journal or logs. Configure
`NODE_DATA_DIR` to a persistent local directory and run:

```powershell
go run ./cmd/virtual-node
```

`NODE_STEPS=0` runs continuously; a positive value runs a bounded simulation.
`NODE_STEP_DELAY_SECONDS` controls wall-clock pacing while the model advances
using its logical `step_minutes`. `NODE_START_AT` optionally fixes the logical
start time. Alternatively, start the Compose profile with a registered device:

```powershell
docker compose --profile node up --build
```

The node uses the accepted R06 packed-columnar journal for durable identities,
sequences, bounded retention, acknowledgement/reclamation, and loss accounting;
the initial network format remains grouped JSON. A small durable event outbox
associates simulated actuation/safety events with the journal message. Retries
retain message IDs and sequences, process partial acknowledgements, respect
`Retry-After`, and use exponential backoff with jitter without a lifetime retry
ceiling. Policy/configuration updates are validated before activation at an
interval boundary; an invalid or stale update leaves the last valid local state
active.

## Verification

Focused Go tests cover canonical idempotency inputs, partial acknowledgements,
R06 identity persistence, desired-state validation, local safety, and operation
while the backend is unavailable. The original Stage 2–3 runtime acceptance was
performed with
[`scripts/verify-stage2-3.ps1`](../../scripts/verify-stage2-3.ps1); that harness
now drives the final 480-step Stage 5 acceptance. See
[`STAGE5_ACCEPTANCE.md`](STAGE5_ACCEPTANCE.md) for the current command, CI
workflow, scenarios, and evidence mapping.
