# Automation Logic

Status: Proposed | Version: 0.1 | Last Updated: 2026-12-03

No watering automation is implemented. Thresholds must not be guessed from
generic examples: they depend on the plant, medium, container, sensor
calibration, and water delivery behavior.

## Intended control policy

1. Require explicit operator enablement; default disabled.
2. Check sensor validity/freshness, device state, reservoir/containment signals
   if available, and manual inhibit before considering a request.
3. Require a plant/medium-specific threshold derived from documented
   observation or authoritative guidance.
4. Enforce a maximum single run, cooldown, and daily limit once safely measured.
5. Stop on manual inhibit, invalid/stale input, unexpected restart, or detected
   fault; report the reason.
6. Require operator review after a fault rather than silently resuming.

All limits, thresholds, timings, hysteresis, and recovery rules are TBD.

## Manual override

A physical or otherwise independent stop/inhibit is required. Dashboard
commands are useful but do not by themselves establish a safe physical stop.
The selected mechanism and precedence must be documented and tested before
actuation.

## Test cases before enabling

- Below/above threshold and boundary/hysteresis behavior.
- Missing, stale, implausible, or contradictory sensor readings.
- Duplicate command, controller reboot, network loss, and host restart.
- Maximum runtime/cooldown and repeated request suppression.
- Manual stop during a run and after a fault.
- Pump disconnected, blocked, dry-run, or abnormal flow as applicable.

Until implementation evidence and safety tests exist, operate manually with
automation disabled.
