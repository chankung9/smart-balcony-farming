//go:build protoconformance

package telemetrypb

import (
	"reflect"
	"testing"
	"time"

	telemetry "compact-telemetry-poc"
	"google.golang.org/protobuf/proto"
)

func TestGeneratedSchemaInteroperatesWithProtoWire(t *testing.T) {
	config := telemetry.DatasetConfigFor(telemetry.BenchmarkCase{
		ID: "proto-conformance", Duration: 10 * time.Minute, Interval: time.Minute,
	}, false, 20261207)
	generator, err := telemetry.NewDatasetGenerator(config)
	if err != nil {
		t.Fatal(err)
	}
	var records []telemetry.Record
	for {
		record, ok, err := generator.Next()
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		records = append(records, record)
	}
	codec := telemetry.ProtoCodec{}
	for _, record := range records {
		wire, err := codec.EncodeRecord(record)
		if err != nil {
			t.Fatal(err)
		}
		var generated ObservationRecord
		if err := proto.Unmarshal(wire, &generated); err != nil {
			t.Fatal(err)
		}
		if generated.GetFormatVersion() != 1 || generated.GetSchemaVersion() != 1 ||
			generated.GetSequence() != record.Sequence || generated.GetMetric() != record.Observation.Metric ||
			!reflect.DeepEqual(generated.Value, record.Observation.Value) {
			t.Fatalf("generated record fields differ for sequence %d", record.Sequence)
		}
		generatedWire, err := proto.Marshal(&generated)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := codec.DecodeRecord(generatedWire)
		if err != nil || !reflect.DeepEqual(decoded, record) {
			t.Fatalf("generated record -> protowire differs: %v", err)
		}
	}
	observation := records[0].Observation
	metadata := telemetry.Metadata{
		DeviceID: config.DeviceID, ProviderID: observation.ProviderID,
		SourceType: observation.SourceType, SpatialContext: observation.SpatialContext,
		TemporalResolution: observation.TemporalResolution,
	}
	wire, err := codec.EncodeBlock(metadata, records)
	if err != nil {
		t.Fatal(err)
	}
	var generatedBlock ObservationBlock
	if err := proto.Unmarshal(wire, &generatedBlock); err != nil {
		t.Fatal(err)
	}
	if generatedBlock.GetDeviceId() != metadata.DeviceID || len(generatedBlock.Records) != len(records) {
		t.Fatal("generated block lost device identity or records")
	}
	generatedWire, err := proto.Marshal(&generatedBlock)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := codec.DecodeBlock(generatedWire)
	if err != nil || !reflect.DeepEqual(decoded.Metadata, metadata) || !reflect.DeepEqual(decoded.Records, records) {
		t.Fatalf("generated block -> protowire differs: %v", err)
	}
}
