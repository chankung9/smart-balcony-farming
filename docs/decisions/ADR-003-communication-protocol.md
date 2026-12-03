# ADR-003: Communication Protocol

- Status: Proposed
- Date: 2026-12-03
- Context: Candidate ESP32 firmware may need to expose readings and receive control requests from an optional local dashboard/automation host. Network availability and failure behavior matter for safe actuation.
- Decision: Defer the protocol choice. Compare ESPHome's supported native integration/API with MQTT only after confirming the host, access model, security needs, and offline behavior.
- Alternatives: ESPHome native API; MQTT broker on a trusted local network; standalone logging/manual operation without a network.
- Pros: ESPHome's native integration may reduce infrastructure for a single Home Assistant installation; MQTT may offer broader decoupling if justified; no network reduces attack surface and dependencies.
- Cons: Any network-mediated actuator introduces availability and authentication considerations; MQTT adds broker/configuration overhead; native integration may constrain interoperability.
- Consequences: Do not implement control until disconnection, authorization, stale-state, and reconnect behavior are specified and tested.
- Open Questions: Is Home Assistant available? Is there a trusted local network? What minimum monitoring remains useful while disconnected?
