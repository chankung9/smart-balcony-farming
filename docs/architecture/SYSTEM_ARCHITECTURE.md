# System Architecture

Status: Proposed | Version: 0.1 | Last Updated: 2026-12-03

The diagram presents a candidate local architecture, not a selected or
implemented design. Home Assistant is optional pending host availability,
complexity, and budget review. No cloud component is proposed.

```mermaid
flowchart TB
  subgraph Balcony["Balcony installation"]
    Plant["Plant, container, medium<br/>method and plant TBD"]
    Air["Candidate air temperature / humidity sensor"]
    Light["Candidate ambient light sensor"]
    Moisture["Candidate medium-moisture sensor"]
    MCU["Candidate ESP32-class edge controller<br/>firmware and model TBD"]
    Switch["Proposed pump control stage<br/>topology and ratings TBD"]
    Pump["Candidate low-voltage pump<br/>not selected"]
    Reservoir["Water reservoir and leak containment<br/>design TBD"]
    Air --> MCU
    Light --> MCU
    Moisture --> MCU
    MCU -. "bounded request only after safety review" .-> Switch
    Switch --> Pump --> Plant
    Reservoir --> Pump
    Plant --> Moisture
  end
  MCU <--> |"local protocol TBD"| HA["Optional Home Assistant host"]
  HA --> History["History / dashboard"]
  Operator["Operator"] --> Manual["Manual stop / inhibit<br/>implementation TBD"]
  Manual -. "must override automation" .-> Switch
```

## Candidate boundaries

- Sensor acquisition and basic validity checks should occur at the edge.
- If Home Assistant participates in automation, the design must define
  what happens when the host or network is unavailable.
- An actuator output should default to a non-irrigating state on reset or fault,
  subject to hardware validation; software alone is not a safety guarantee.
- The physical manual stop and leak/overflow mitigation design are unresolved.

## Validation required before implementation

- Confirm sensor electrical compatibility with exact board/module variants.
- Confirm enclosure and placement for sun, rain, condensation, and heat.
- Validate the power budget including startup/current behavior of the pump.
- Select a driver with suitable ratings and protective/isolation measures based
  on manufacturer documentation and competent review.
- Test boot, brownout, disconnect, stale data, and network loss behavior.
