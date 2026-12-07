package telemetry

import (
	"fmt"
	"os"
	"reflect"
	"runtime"
	"testing"
	"time"
)

type v2CodecWorkload struct {
	Manifest          DatasetManifest
	EncodedBytes      uint64
	EncodeNanoseconds int64
	DecodeNanoseconds int64
}

func runV2CodecWorkload(config DatasetConfig, codec Codec) (v2CodecWorkload, error) {
	generator, err := NewDatasetGenerator(config)
	if err != nil {
		return v2CodecWorkload{}, err
	}
	var result v2CodecWorkload
	var batch []Record
	var metadata Metadata
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		start := time.Now()
		data, err := codec.EncodeBlock(metadata, batch)
		result.EncodeNanoseconds += time.Since(start).Nanoseconds()
		if err != nil {
			return err
		}
		result.EncodedBytes += uint64(len(data))
		start = time.Now()
		block, err := codec.DecodeBlock(data)
		result.DecodeNanoseconds += time.Since(start).Nanoseconds()
		if err != nil {
			return err
		}
		if block.Metadata != metadata || !reflect.DeepEqual(block.Records, batch) {
			return fmt.Errorf("%s codec changed a logical block", codec.Name())
		}
		batch = batch[:0]
		return nil
	}
	for {
		record, ok, err := generator.Next()
		if err != nil {
			return v2CodecWorkload{}, err
		}
		if !ok {
			break
		}
		if len(batch) == 0 {
			metadata = metadataFor(config.DeviceID, record.Observation)
		}
		batch = append(batch, record)
		if len(batch) == 256 {
			if err := flush(); err != nil {
				return v2CodecWorkload{}, err
			}
		}
	}
	if err := flush(); err != nil {
		return v2CodecWorkload{}, err
	}
	result.Manifest = generator.Manifest()
	return result, nil
}

func TestV2RepresentativeResourceEvidence(t *testing.T) {
	path := os.Getenv("TELEMETRY_V2_RESOURCE_EVIDENCE")
	if path == "" {
		t.Skip("set TELEMETRY_V2_RESOURCE_EVIDENCE to run resource measurements")
	}
	codecs := []Codec{
		JSONLBlockCodec{}, ColumnarCodec{}, ColumnarCodec{CBOR: true}, ColumnarProtoCodec{},
		PackedColumnarCodec{}, PackedColumnarCodec{Delta: true},
	}
	warmup := DatasetConfigFor(BenchmarkCase{ID: "v2-warmup", Duration: time.Hour, Interval: time.Minute}, false, 20261207)
	for _, codec := range codecs {
		if _, err := runV2CodecWorkload(warmup, codec); err != nil {
			t.Fatal(err)
		}
	}
	type measurement struct {
		Dataset           string    `json:"dataset"`
		Candidate         string    `json:"candidate"`
		Iteration         int       `json:"iteration"`
		Observations      uint64    `json:"observations"`
		CanonicalSHA256   string    `json:"canonical_sha256"`
		PayloadBytes      uint64    `json:"payload_bytes"`
		EncodeNanoseconds int64     `json:"encode_nanoseconds"`
		DecodeNanoseconds int64     `json:"decode_nanoseconds"`
		AllocatedBytes    uint64    `json:"aggregate_allocated_bytes"`
		AllocationCount   uint64    `json:"allocation_count"`
		WallNanoseconds   int64     `json:"wall_nanoseconds"`
		ProcessCPUNS      *uint64   `json:"process_cpu_nanoseconds"`
		ProcessCPUError   string    `json:"process_cpu_error,omitempty"`
		Heap              heapPeaks `json:"heap"`
	}
	var rows []measurement
	for _, irregular := range []bool{false, true} {
		config := DatasetConfigFor(BenchmarkCases()[4], irregular, 20261207)
		for iteration := 1; iteration <= 3; iteration++ {
			for _, codec := range codecs {
				runtime.GC()
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				cpuStart, cpuStartErr := processCPUNanoseconds()
				stop := make(chan struct{})
				peaks := make(chan heapPeaks, 1)
				start := time.Now()
				go sampleHeap(stop, peaks)
				workload, runErr := runV2CodecWorkload(config, codec)
				close(stop)
				heap := <-peaks
				wall := time.Since(start)
				cpuEnd, cpuEndErr := processCPUNanoseconds()
				runtime.ReadMemStats(&after)
				if runErr != nil {
					t.Fatal(runErr)
				}
				if workload.Manifest.ObservationCount == 0 || workload.EncodeNanoseconds <= 0 ||
					workload.DecodeNanoseconds <= 0 || after.TotalAlloc < before.TotalAlloc || after.Mallocs < before.Mallocs {
					t.Fatal("invalid codec resource measurement")
				}
				row := measurement{
					Dataset: config.Name, Candidate: codec.Name(), Iteration: iteration,
					Observations: workload.Manifest.ObservationCount, CanonicalSHA256: workload.Manifest.CanonicalSHA256,
					PayloadBytes: workload.EncodedBytes, EncodeNanoseconds: workload.EncodeNanoseconds,
					DecodeNanoseconds: workload.DecodeNanoseconds, AllocatedBytes: after.TotalAlloc - before.TotalAlloc,
					AllocationCount: after.Mallocs - before.Mallocs, WallNanoseconds: wall.Nanoseconds(), Heap: heap,
				}
				if cpuStartErr != nil {
					row.ProcessCPUError = cpuStartErr.Error()
				} else if cpuEndErr != nil {
					row.ProcessCPUError = cpuEndErr.Error()
				} else if cpuEnd < cpuStart {
					row.ProcessCPUError = "process CPU clock moved backwards"
				} else {
					cpu := cpuEnd - cpuStart
					row.ProcessCPUNS = &cpu
				}
				rows = append(rows, row)
			}
		}
	}
	writeEvidence(t, path, struct {
		Suite        string        `json:"suite"`
		GoVersion    string        `json:"go_version"`
		OS           string        `json:"os"`
		Arch         string        `json:"architecture"`
		Method       string        `json:"method"`
		Measurements []measurement `json:"measurements"`
	}{
		Suite: "v2-codec-resource", GoVersion: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH,
		Method:       "one-hour codec warmup; 256-record blocks; three B02 30-day repetitions per regular/irregular variant; codec-only encode/decode timers, whole-workload wall and process CPU include generation, verification, GC and 1ms heap sampler; allocations are aggregate, heap peaks sampled; Windows process CPU accounting is coarse; no journal, network or filesystem measurement",
		Measurements: rows,
	})
	t.Logf("recorded %d codec resource measurements", len(rows))
}
