# ADR-004: Provider-independent observations for the simulation POC

Status: Accepted for the isolated experiment only
Date: 2026-12-04

## Context

The project needs to evaluate AquaCrop without binding future automation to its
model, dependencies or assumptions. Simulated field-scale daily values do not
establish equivalence to physical balcony sensors. Existing hardware and transport
ADRs remain separate decisions.

## Decision

Keep all executable POC code and dependency pins under
`experiments/aquacrop-poc/`. AquaCrop is an optional experimental provider; it is
not a repository-wide or production dependency. No production integration is
approved by this ADR.

`observation.py` and `observation.schema.json` define metric, value, unit,
timestamp, provider ID, source type, quality status, spatial context and temporal
resolution. Invalid, missing and unsupported observations carry null values.
Simulation, mock and physical-measurement provenance must remain distinct.

The read-only consumer depends on the observation contract and a structural
provider interface (`observations(metric)`), not AquaCrop. Callers select a
provider per metric. `AquaCropProvider` translates native exported tables and
units; `MockProvider` demonstrates replacement without changing the consumer.
The runner alone constructs AquaCrop models. The contract, mock provider and
consumer can run with the Python standard library and no installed AquaCrop.

## Consequences and limits

This provides a small replaceable boundary without a registry, service framework,
automation engine, firmware or dashboard. A future API or physical-sensor adapter
must preserve provenance, units, quality, spatial support and time semantics;
interface compatibility alone does not establish scientific interchangeability.

The current daily observations represent a 1.2 m field soil profile using example
Tunis weather. They do not validate pots, Bangkok weather or sub-daily control.
The stock AquaCrop 3.1.2 heat-stress discrepancy remains visible in a strict
expected-failure test. Heat-impact evaluation and production decisions remain
blocked pending resolution and appropriate experimental validation.

## Verification

The POC tests cover per-metric selection, provider replacement, contract rejection,
provenance and execution of the mock consumer with site-packages disabled.
See the POC pre-merge review for actual clean-checkout commands and results.
