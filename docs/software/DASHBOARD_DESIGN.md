# Dashboard Design

Status: Proposed | Version: 0.1 | Last Updated: 2026-12-03

Home Assistant is a candidate dashboard and history host, not yet selected or
installed. No dashboard exists.

## Planned information

- Current sensor values with units, freshness, and unavailable/fault state.
- Recent trends for selected signals with clear time range and gaps.
- Controller connectivity and firmware/configuration identity.
- Irrigation enable state, last action, reason, and fault/interlock status if
  actuation is implemented.
- Manual inhibit/stop control with unambiguous disabled/active indication.
- Links or references to calibration and experiment records.

## Operational behavior

The dashboard must not hide stale data or turn an unavailable reading into a
normal value. Control actions should show the resulting state and must respect
the independent safety path. UI availability must not be required for a safe
pump-off state. Authentication and local-network access require review before
deployment.

## Open questions

- Is Home Assistant already available, or would its host cost exceed the
  project budget?
- Which history and retention features are necessary?
- Does the deployment need a physical control independent of the dashboard?
