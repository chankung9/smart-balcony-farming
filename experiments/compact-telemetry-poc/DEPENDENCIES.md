# Dependency and license inventory

Versions are pinned in `go.mod` and checksummed in `go.sum`. License text is
available in each downloaded module's `LICENSE` file.

| Module | Version | Use | License |
|---|---:|---|---|
| `github.com/fxamacker/cbor/v2` | v2.7.0 | Canonical CBOR encoding and bounded CBOR decoding | MIT |
| `github.com/x448/float16` | v0.8.4 | CBOR dependency | MIT |
| `google.golang.org/protobuf` | v1.36.6 | Protobuf wire-format (`protowire`) encoding and decoding | BSD-3-Clause |
| `github.com/golang/protobuf` | v1.5.0 | Protobuf module graph dependency | BSD-3-Clause |
| `github.com/google/go-cmp` | v0.5.5 | Protobuf module/test dependency | BSD-3-Clause |
| `golang.org/x/xerrors` | v0.0.0-20191204190536-9bdfabe68543 | Protobuf module graph dependency | BSD-3-Clause |

No dependency is used by the production application or existing automation
engine. The POC's HTTP server and journal use the Go standard library.

## Protobuf generation

The harness directly uses the pinned official `protowire` implementation and
keeps generated code out of the committed tree. For users wishing to regenerate
Go message types from the versioned schema, use `protoc` 29.3 and
`protoc-gen-go` v1.36.6 as shown in `README.md`.
