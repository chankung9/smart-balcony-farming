module closed-loop-simulation-poc

go 1.22

require container-water-balance-poc v0.0.0

require compact-telemetry-poc v0.0.0

require (
	github.com/fxamacker/cbor/v2 v2.7.0 // indirect
	github.com/x448/float16 v0.8.4 // indirect
	google.golang.org/protobuf v1.36.6 // indirect
)

replace container-water-balance-poc => ../container-water-balance-poc

replace compact-telemetry-poc => ../compact-telemetry-poc
