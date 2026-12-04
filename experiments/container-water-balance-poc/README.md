# Container water balance POC

Independent, offline experimental provider following [ADR-004](../../docs/decisions/ADR-004-experimental-observation-providers.md).
Go implements the model; a small Python adapter reuses the existing observation
contract and unchanged consumer. Neither AquaCrop nor third-party packages are
needed. No production integration or physical validation is implied.

## Reproduce

From this directory, with Go and Python on PATH:

```powershell
$env:GOCACHE="$PWD/build/go-cache"
$env:APPDATA="$PWD/build/offline-config" # task-local Go configuration
$env:GOPROXY='off'
$env:GOSUMDB='off'
$env:GOTOOLCHAIN='local'
$env:GOVCS='*:off'
go telemetry off
go env GOTELEMETRY # must print off
go test -count=1 -v .
go vet .
python -B -S run.py
python -B -S -m unittest -v test_provider
```

Tested on Windows amd64 with Go 1.27.1 and Python 3.12.16. The Go module declares
1.22 language compatibility; other runtime/platform combinations were not tested.
The machine's Python command is a Store stub; actual execution used
`C:/Users/PC/.cache/codex-runtimes/codex-primary-runtime/dependencies/python/python.exe`.
Set GOCACHE to a writable location. A sandbox-denied Go telemetry token warning
occurred on stderr; the simulation, tests and vet still exited successfully.
These environment changes apply to the current PowerShell process and its children.
The user-wide telemetry configuration is not changed. On POSIX use shell exports
and XDG_CONFIG_HOME for the task-local configuration instead of APPDATA.

`run.py` regenerates four artifacts: raw interval balances, one representative
normalized observation series, a comparison CSV and SVG. The integration suite
runs Go twice and verifies all four generated artifacts byte-for-byte against
the files in `results/`. It also tests malformed CLI inputs. Build cache is ignored
by the existing repository rules. No network is required after installing runtimes.

## Files and interface

- `model.go`: stateless water balance, independently testable with interval totals.
- `main.go`: strict JSON input, time grid and deterministic scenario execution.
- `provider.py`: `ContainerWaterBalanceProvider(run).observations(metric)`.
- `scenarios.json`: geometry, capacity, initial VWC, forcing and time steps.
- `model_test.go`, `test_provider.py`: arithmetic, boundary, time and contract tests.
- `run.py`, `results/`: reproducible evidence and [comparison chart](results/comparison.svg).
- [PLAN.md](PLAN.md), [REPORT.md](REPORT.md): completion record and research/findings.

Example after `run.py`:

```python
import json
from provider import ContainerWaterBalanceProvider
from consumer import summarize  # existing AquaCrop POC's provider-independent consumer

runs = json.load(open('results/balances.json'))
provider = ContainerWaterBalanceProvider(runs[1])
print(summarize({'soil_water_content': provider}))
```

The sibling experiment's contract and consumer are reused directly, not copied or
modified. Python is only the adapter/export/test layer; all simulation arithmetic
and time stepping are in Go. AquaCrop remains an optional independent provider.

Configuration units and sequencing are defined in REPORT.md. Irrigation events
occur at the start of an interval and must align with the selected grid. Missing
required geometry and invalid values fail execution; missing numeric rainfall/ET
fields default to zero, as do omitted irrigation lists. Start requires an offset.
For direct CLI output use `go run . scenarios.json`; stdout contains JSON only.

![Synthetic soil moisture comparison](results/comparison.svg)
