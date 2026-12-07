package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	telemetry "compact-telemetry-poc"
)

const benchmarkSeed = int64(20261207)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "bench" {
		fmt.Fprintln(os.Stderr, "usage: telemetry bench [-out results] [-block-size 256]")
		os.Exit(2)
	}
	flags := flag.NewFlagSet("bench", flag.ExitOnError)
	outDir := flags.String("out", "results", "directory for manifests and machine-readable measurements")
	blockSize := flags.Int("block-size", 256, "primary logical records per block")
	if err := flags.Parse(os.Args[2:]); err != nil {
		fatal(err)
	}
	if *blockSize < 1 || *blockSize > telemetry.MaxBlockRecords {
		fatal(fmt.Errorf("block size must be between 1 and %d", telemetry.MaxBlockRecords))
	}
	if err := run(*outDir, *blockSize); err != nil {
		fatal(err)
	}
}

func run(outDir string, blockSize int) error {
	if err := os.MkdirAll(filepath.Join(outDir, "manifests"), 0o755); err != nil {
		return err
	}
	forms := telemetry.BenchmarkForms(blockSize)
	warmupConfig := telemetry.DatasetConfigFor(
		telemetry.BenchmarkCase{ID: "warmup", Duration: time.Hour, Interval: time.Minute}, false, benchmarkSeed,
	)
	for _, form := range forms {
		if _, row, err := telemetry.RunBenchmark(warmupConfig, form, 0); err != nil {
			return fmt.Errorf("warm-up %s/%s: %w", form.Format, form.Form, err)
		} else if err := telemetry.ValidateBenchmarkCase(row); err != nil {
			return fmt.Errorf("warm-up %s/%s: %w", form.Format, form.Form, err)
		}
	}
	mainPath := filepath.Join(outDir, "benchmark_raw.jsonl")
	mainFile, err := os.Create(mainPath)
	if err != nil {
		return err
	}
	mainWriter := bufio.NewWriter(mainFile)
	var allRows []telemetry.BenchmarkRow
	var checksumByCase = make(map[string]string)
	for _, benchmarkCase := range telemetry.BenchmarkCases() {
		for _, irregular := range []bool{false, true} {
			config := telemetry.DatasetConfigFor(benchmarkCase, irregular, benchmarkSeed)
			var manifestChecksum string
			for _, form := range forms {
				manifest, row, err := telemetry.RunBenchmark(config, form, 1)
				if err != nil {
					return closeWithError(mainWriter, mainFile, fmt.Errorf("%s %s %s/%s: %w", config.Name, manifestChecksum, form.Format, form.Form, err))
				}
				if err := telemetry.ValidateBenchmarkCase(row); err != nil {
					return closeWithError(mainWriter, mainFile, err)
				}
				if manifestChecksum == "" {
					manifestChecksum = manifest.CanonicalSHA256
					if err := writeJSON(filepath.Join(outDir, "manifests", config.Name+".json"), manifest); err != nil {
						return closeWithError(mainWriter, mainFile, err)
					}
				} else if manifestChecksum != manifest.CanonicalSHA256 {
					return closeWithError(mainWriter, mainFile, fmt.Errorf("canonical checksum changed across candidates for %s", config.Name))
				}
				if err := writeJSONLine(mainWriter, row); err != nil {
					return closeWithError(mainWriter, mainFile, err)
				}
				allRows = append(allRows, row)
				fmt.Printf("%s %s %s/%s %d records %d bytes\n", config.Name, manifest.CanonicalSHA256[:12], form.Format, form.Form, row.Observations, row.PayloadBytes)
			}
			checksumByCase[config.Name] = manifestChecksum
		}
	}
	if err := mainWriter.Flush(); err != nil {
		_ = mainFile.Close()
		return err
	}
	if err := mainFile.Close(); err != nil {
		return err
	}
	if err := writeSummary(outDir, allRows); err != nil {
		return err
	}
	if err := writeBlockSweep(outDir); err != nil {
		return err
	}
	if err := writePerformanceRepeats(outDir, blockSize); err != nil {
		return err
	}
	if err := writeNetworkResults(outDir); err != nil {
		return err
	}
	if err := writeEnvironment(outDir, blockSize, checksumByCase); err != nil {
		return err
	}
	return nil
}

func writeNetworkResults(outDir string) error {
	config := telemetry.DatasetConfigFor(telemetry.BenchmarkCases()[2], false, benchmarkSeed)
	rows, err := telemetry.RunNetworkBenchmark(config, 256)
	if err != nil {
		return err
	}
	file, err := os.Create(filepath.Join(outDir, "network_results.jsonl"))
	if err != nil {
		return err
	}
	writer := bufio.NewWriter(file)
	for _, row := range rows {
		if err := writeJSONLine(writer, row); err != nil {
			_ = file.Close()
			return err
		}
	}
	if err := writer.Flush(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func writeSummary(outDir string, rows []telemetry.BenchmarkRow) error {
	var jsonl, grouped = make(map[string]uint64), make(map[string]uint64)
	for _, row := range rows {
		if row.Format == "C01 JSON Lines" {
			jsonl[row.DatasetID] = row.PayloadBytes
		}
		if row.Format == "C01 grouped JSON" {
			grouped[row.DatasetID] = row.PayloadBytes
		}
	}
	path := filepath.Join(outDir, "benchmark_summary.csv")
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	writer := csv.NewWriter(file)
	headers := []string{
		"dataset_id", "variant", "format", "form", "block_records", "observations",
		"payload_bytes", "persistent_journal_content_bytes", "bytes_per_observation",
		"bytes_per_sampling_instant", "header_and_framing_bytes", "journal_framing_bytes",
		"http_request_count", "reduction_vs_jsonl", "reduction_vs_grouped_json",
		"encode_nanoseconds", "decode_nanoseconds", "encode_records_per_second",
		"decode_records_per_second", "allocation_count", "allocated_bytes", "round_trip_equivalent",
	}
	if err := writer.Write(headers); err != nil {
		_ = file.Close()
		return err
	}
	for _, row := range rows {
		baseJSON := float64(jsonl[row.DatasetID])
		baseGrouped := float64(grouped[row.DatasetID])
		reductionJSON := (baseJSON - float64(row.PayloadBytes)) / baseJSON
		reductionGrouped := (baseGrouped - float64(row.PayloadBytes)) / baseGrouped
		fields := []string{
			row.DatasetID, variantFromName(row.DatasetID), row.Format, row.Form,
			fmt.Sprint(row.BlockRecords), fmt.Sprint(row.Observations), fmt.Sprint(row.PayloadBytes),
			fmt.Sprint(row.JournalBytes), fmt.Sprintf("%.6f", row.BytesPerObservation),
			fmt.Sprintf("%.6f", row.BytesPerSample), fmt.Sprint(row.FramingBytes),
			fmt.Sprint(row.JournalFramingBytes), fmt.Sprint(row.RequestCount),
			fmt.Sprintf("%.6f", reductionJSON), fmt.Sprintf("%.6f", reductionGrouped),
			fmt.Sprint(row.EncodeNanoseconds), fmt.Sprint(row.DecodeNanoseconds),
			fmt.Sprintf("%.3f", row.EncodeRecordsPerSec), fmt.Sprintf("%.3f", row.DecodeRecordsPerSec),
			fmt.Sprint(row.AllocationCount), fmt.Sprint(row.AllocatedBytes), fmt.Sprint(row.RoundTripEquivalent),
		}
		if err := writer.Write(fields); err != nil {
			_ = file.Close()
			return err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func writeBlockSweep(outDir string) error {
	file, err := os.Create(filepath.Join(outDir, "block_size_sweep.jsonl"))
	if err != nil {
		return err
	}
	writer := bufio.NewWriter(file)
	benchmarkCase := telemetry.BenchmarkCases()[0]
	codecs := []string{"C01 grouped JSON", "C02 CBOR", "C03 Protocol Buffers", "C04 custom packed"}
	for _, irregular := range []bool{false, true} {
		config := telemetry.DatasetConfigFor(benchmarkCase, irregular, benchmarkSeed)
		for _, size := range []int{64, 256, 1024} {
			for _, form := range telemetry.BenchmarkForms(size) {
				found := false
				for _, candidate := range codecs {
					if form.Format == candidate && form.Block > 0 {
						found = true
						break
					}
				}
				if !found {
					continue
				}
				_, row, err := telemetry.RunBenchmark(config, form, 1)
				if err != nil {
					_ = file.Close()
					return fmt.Errorf("block sweep %s/%d: %w", config.Name, size, err)
				}
				if err := writeJSONLine(writer, row); err != nil {
					_ = file.Close()
					return err
				}
			}
		}
	}
	if err := writer.Flush(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func writePerformanceRepeats(outDir string, blockSize int) error {
	file, err := os.Create(filepath.Join(outDir, "performance_repeats.jsonl"))
	if err != nil {
		return err
	}
	writer := bufio.NewWriter(file)
	benchmarkCase := telemetry.BenchmarkCases()[4]
	for _, irregular := range []bool{false, true} {
		config := telemetry.DatasetConfigFor(benchmarkCase, irregular, benchmarkSeed)
		for iteration := 1; iteration <= 3; iteration++ {
			for _, form := range telemetry.BenchmarkForms(blockSize) {
				_, row, err := telemetry.RunBenchmark(config, form, iteration)
				if err != nil {
					_ = file.Close()
					return fmt.Errorf("performance repeat %s iteration %d: %w", config.Name, iteration, err)
				}
				if err := writeJSONLine(writer, row); err != nil {
					_ = file.Close()
					return err
				}
			}
		}
	}
	if err := writer.Flush(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func writeEnvironment(outDir string, blockSize int, checksums map[string]string) error {
	type environment struct {
		OS                  string            `json:"os"`
		Architecture        string            `json:"architecture"`
		GoVersion           string            `json:"go_version"`
		CPUCount            int               `json:"logical_cpu_count"`
		PrimaryBlockRecords int               `json:"primary_block_records"`
		Seed                int64             `json:"seed"`
		GeneratorVersion    string            `json:"generator_version"`
		DependencyVersions  map[string]string `json:"dependencies"`
		Checksums           map[string]string `json:"dataset_checksums"`
		PeakMemoryNote      string            `json:"peak_memory_note"`
		Compression         string            `json:"compression"`
		HTTPBoundary        string            `json:"http_measurement_boundary"`
	}
	return writeJSON(filepath.Join(outDir, "environment.json"), environment{
		OS: runtime.GOOS, Architecture: runtime.GOARCH, GoVersion: runtime.Version(),
		CPUCount: runtime.NumCPU(), PrimaryBlockRecords: blockSize,
		Seed: benchmarkSeed, GeneratorVersion: telemetry.GeneratorVersion,
		DependencyVersions: map[string]string{
			"github.com/fxamacker/cbor/v2": "v2.7.0",
			"google.golang.org/protobuf":   "v1.36.6",
		},
		Checksums:      checksums,
		PeakMemoryNote: "Peak memory is not measured; allocation counters are aggregate total allocations.",
		Compression:    "none; primary uncompressed comparison",
		HTTPBoundary:   "Serialized payload and JSON acknowledgement bodies only; HTTP headers, TLS, and lower layers excluded.",
	})
}

func writeJSON(path string, value any) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func writeJSONLine(writer *bufio.Writer, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = writer.Write(append(raw, '\n'))
	return err
}

func variantFromName(name string) string {
	if len(name) >= 9 && name[len(name)-9:] == "irregular" {
		return "irregular"
	}
	return "regular"
}

func closeWithError(writer *bufio.Writer, file *os.File, err error) error {
	_ = writer.Flush()
	_ = file.Close()
	return err
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
