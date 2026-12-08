package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	compact "compact-telemetry-poc"
)

type stage3JournalSink struct {
	journal         *compact.LocalJournal
	config          SimulationConfig
	storageFailures []error
	syncFailures    []error
	syncSteps       []int
	records         []compact.Record
	syncInterval    int
	syncAt          func(int) error
}

func (s *stage3JournalSink) Publish(record TelemetryRecord) error {
	observation := compact.Observation{
		Metric: record.Observation.Metric, Value: record.Observation.Value,
		Unit: record.Observation.Unit, Timestamp: record.Observation.Timestamp,
		ProviderID: record.Observation.ProviderID, SourceType: record.Observation.SourceType,
		QualityStatus: record.Observation.QualityStatus,
		SpatialContext: compact.SpatialContext{
			SiteID:  record.Observation.SpatialContext["site_id"].(string),
			Support: record.Observation.SpatialContext["support"].(string),
		},
		TemporalResolution: record.Observation.TemporalResolution,
	}
	if err := s.append(observation, compact.RetentionP3Routine); err != nil {
		return err
	}
	if len(record.Executions) > 0 {
		depthMM := record.ActualDeliveredL / s.config.Model.AreaM2
		event := observation
		event.Metric = "irrigation_depth"
		event.Unit = "mm"
		event.Value = &depthMM
		if err := s.append(event, compact.RetentionP2Actuator); err != nil {
			return err
		}
	}
	stepCount := s.config.DurationHours * 60 / s.config.StepMinutes
	if s.syncAt != nil && s.syncInterval > 0 &&
		((record.Step+1)%s.syncInterval == 0 || record.Step == stepCount-1) {
		s.syncSteps = append(s.syncSteps, record.Step)
		if err := s.syncAt(record.Step); err != nil {
			s.syncFailures = append(s.syncFailures, err)
			return fmt.Errorf("local telemetry synchronization at step %d: %w", record.Step, err)
		}
	}
	return nil
}

func (s *stage3JournalSink) append(observation compact.Observation, priority compact.RetentionPriority) error {
	result, err := s.journal.Append(observation, priority)
	if err != nil {
		s.storageFailures = append(s.storageFailures, err)
		return fmt.Errorf("local telemetry append: %w", err)
	}
	if result.State == compact.AppendRejected {
		err := fmt.Errorf("local telemetry sequence %d was explicitly rejected", result.Record.Sequence)
		s.storageFailures = append(s.storageFailures, err)
		return err
	}
	s.records = append(s.records, result.Record)
	return nil
}

type stage3CapturedReceiver struct {
	receiver *compact.Receiver
	codec    compact.Codec
	records  []compact.Record
}

func (r *stage3CapturedReceiver) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	payload, err := io.ReadAll(request.Body)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	if request.Header.Get("X-Telemetry-Format") == "grouped-json" {
		block, err := r.codec.DecodeBlock(payload)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		r.records = append(r.records, block.Records...)
	}
	request.Body = io.NopCloser(bytes.NewReader(payload))
	r.receiver.ServeHTTP(writer, request)
}

func stage3OpenJournal(t *testing.T, limits compact.LocalJournalLimits) *compact.LocalJournal {
	t.Helper()
	journal, err := compact.OpenLocalJournal(
		t.TempDir(), compact.PackedColumnarCodec{Delta: true}, limits,
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := journal.Close(); err != nil {
			t.Error(err)
		}
	})
	return journal
}

func stage3RunSimulation(t *testing.T, sink TelemetrySink) SimulationResult {
	t.Helper()
	experiment, policy, updates, err := loadExperiment(".")
	if err != nil {
		t.Fatal(err)
	}
	result, err := RunSimulation(experiment.Simulation, "closed_loop", SimulationOptions{
		PolicyData: policy, PolicyUpdates: updates, TelemetrySink: sink,
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func stage3Baseline(t *testing.T) SimulationResult {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("results", "closed-loop.json"))
	if err != nil {
		t.Fatal(err)
	}
	var baseline SimulationResult
	if err := json.Unmarshal(data, &baseline); err != nil {
		t.Fatal(err)
	}
	return baseline
}

func stage3AssertControlMatches(t *testing.T, got, want SimulationResult) {
	t.Helper()
	if got.Config != want.Config || len(got.Records) != len(want.Records) {
		t.Fatalf("simulation setup or interval count differs from deterministic baseline: config=%+v intervals=%d; want config=%+v intervals=%d",
			got.Config, len(got.Records), want.Config, len(want.Records))
	}
	for i := range got.Records {
		actual, expected := got.Records[i], want.Records[i]
		actual.TelemetryStatus = expected.TelemetryStatus
		if !reflect.DeepEqual(actual, expected) {
			t.Fatalf("autonomous control differs from deterministic baseline at step %d:\n got: %+v\nwant: %+v",
				i, actual, expected)
		}
	}
	actualSummary, expectedSummary := got.Summary, want.Summary
	actualSummary.FaultEventCount = expectedSummary.FaultEventCount
	actualSummary.TelemetryFailureCount = expectedSummary.TelemetryFailureCount
	if !reflect.DeepEqual(actualSummary, expectedSummary) {
		t.Fatalf("autonomous control summary differs from deterministic baseline:\n got: %+v\nwant: %+v",
			actualSummary, expectedSummary)
	}
}

func stage3Sync(t *testing.T, journal *compact.LocalJournal, endpoint string) (compact.JournalSyncSummary, error) {
	t.Helper()
	return compact.SynchronizeLocalJournal(
		context.Background(), compact.SyncClient{HTTPClient: &http.Client{Timeout: 2 * time.Second}}, endpoint, journal,
		"grouped-json", 64, compact.RetryPolicy{MaxAttempts: 1},
		&compact.LogicalScheduler{},
	)
}

func stage3CountFaults(result SimulationResult, kind string) int {
	count := 0
	for _, fault := range result.Faults {
		if fault.Kind == kind {
			count++
		}
	}
	return count
}

func stage3RetainedRecords(t *testing.T, journal *compact.LocalJournal) []compact.Record {
	t.Helper()
	pending, err := journal.PendingSyncRecords()
	if err != nil {
		t.Fatal(err)
	}
	records := make([]compact.Record, len(pending))
	for i, entry := range pending {
		records[i] = entry.Record
	}
	return records
}

func TestStage3IN01NormalOperation(t *testing.T) {
	baseline := stage3Baseline(t)
	journal := stage3OpenJournal(t, compact.DefaultLocalJournalLimits())
	serverReceiver := &stage3CapturedReceiver{
		receiver: compact.NewReceiver(compact.MaxPayloadBytes), codec: compact.JSONCodec{},
	}
	server := httptest.NewServer(serverReceiver)
	defer server.Close()
	var syncResults []compact.JournalSyncSummary
	sink := &stage3JournalSink{
		journal: journal, config: baseline.Config, syncInterval: 120,
		syncAt: func(int) error {
			result, err := stage3Sync(t, journal, server.URL+"/v1/telemetry")
			if err != nil {
				return err
			}
			syncResults = append(syncResults, result)
			return nil
		},
	}
	result := stage3RunSimulation(t, sink)
	stage3AssertControlMatches(t, result, baseline)
	if result.Summary.IntervalCount != 480 || result.Summary.WateringEventCount != 1 ||
		result.Summary.ActualDeliveredWaterL != 1.2 || result.Summary.SafetyRejectionCount != 0 ||
		result.Summary.MaximumAbsoluteResidualL > 1e-10 {
		t.Fatalf("unexpected normal closed-loop outcomes: %+v", result.Summary)
	}
	var acknowledged, requests uint64
	for _, syncResult := range syncResults {
		acknowledged += syncResult.Acknowledged
		requests += syncResult.RequestCount
	}
	if len(sink.storageFailures) != 0 || len(sink.syncFailures) != 0 ||
		result.Summary.TelemetryFailureCount != 0 {
		t.Fatalf("normal telemetry failed: storage=%d sync=%d summary=%+v",
			len(sink.storageFailures), len(sink.syncFailures), result.Summary)
	}
	if acknowledged != uint64(len(sink.records)) || len(sink.records) != 481 ||
		serverReceiver.receiver.AcceptedCount() != uint64(len(sink.records)) ||
		!reflect.DeepEqual(serverReceiver.records, sink.records) {
		t.Fatalf("normal telemetry sync did not preserve all local identities and content: sync=%+v captured=%d local=%d",
			syncResults, len(serverReceiver.records), len(sink.records))
	}
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.RetainedRecords != 0 || stats.AcknowledgementFiles != 0 {
		t.Fatalf("normal synchronization did not reclaim acknowledged segments: %+v", stats)
	}
	t.Logf("IN01 baseline match: steps=%d watering=%d delivered_l=%.3f safety_rejections=%d final_vwc=%.12f; journal_records=%d sync_requests=%d acknowledged=%d",
		result.Summary.IntervalCount, result.Summary.WateringEventCount, result.Summary.ActualDeliveredWaterL,
		result.Summary.SafetyRejectionCount, result.Summary.FinalSoilWaterContent,
		len(sink.records), requests, acknowledged)
}

func TestStage3IN02BackendOffline(t *testing.T) {
	baseline := stage3Baseline(t)
	limits := compact.DefaultLocalJournalLimits()
	journal := stage3OpenJournal(t, limits)
	server := httptest.NewServer(compact.NewReceiver(compact.MaxPayloadBytes))
	endpoint := server.URL + "/v1/telemetry"
	server.Close()
	sink := &stage3JournalSink{
		journal: journal, config: baseline.Config, syncInterval: 120,
		syncAt: func(int) error {
			_, err := stage3Sync(t, journal, endpoint)
			return err
		},
	}
	result := stage3RunSimulation(t, sink)
	stage3AssertControlMatches(t, result, baseline)
	if len(sink.syncFailures) != 4 || result.Summary.TelemetryFailureCount != 4 ||
		len(sink.storageFailures) != 0 || len(sink.syncSteps) != 4 ||
		stage3CountFaults(result, "telemetry_failure") != 4 {
		t.Fatalf("offline sync failures were not surfaced while control continued: sync=%d steps=%v storage=%d summary=%+v",
			len(sink.syncFailures), sink.syncSteps, len(sink.storageFailures), result.Summary)
	}
	pending := stage3RetainedRecords(t, journal)
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 481 || stats.RetainedRecords != uint64(len(pending)) ||
		stats.AcknowledgementFiles != 0 || stats.TotalBytes > limits.MaxTotalBytes {
		t.Fatalf("backend outage changed retained telemetry or exceeded storage limits: pending=%d stats=%+v",
			len(pending), stats)
	}
	t.Logf("IN02 baseline match: steps=%d watering=%d delivered_l=%.3f safety_rejections=%d; offline_sync_failures=%d at_steps=%v retained=%d total_bytes=%d/%d",
		result.Summary.IntervalCount, result.Summary.WateringEventCount, result.Summary.ActualDeliveredWaterL,
		result.Summary.SafetyRejectionCount, len(sink.syncFailures), sink.syncSteps,
		len(pending), stats.TotalBytes, limits.MaxTotalBytes)
}

func TestStage3IN03StorageFailure(t *testing.T) {
	baseline := stage3Baseline(t)
	limits := compact.DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxBufferedRecords = 1
	limits.MaxTotalBytes = int64(2*limits.MaxProtectedStateBytes+2*4096) +
		limits.MaxLossLedgerBytes + 2048
	journal := stage3OpenJournal(t, limits)
	sink := &stage3JournalSink{journal: journal, config: baseline.Config}
	result := stage3RunSimulation(t, sink)
	stage3AssertControlMatches(t, result, baseline)
	if result.Summary.IntervalCount != 480 || len(sink.storageFailures) == 0 ||
		result.Summary.TelemetryFailureCount == 0 || result.Summary.WateringEventCount != 1 ||
		result.Summary.ActualDeliveredWaterL != 1.2 ||
		stage3CountFaults(result, "telemetry_failure") != len(sink.storageFailures) {
		t.Fatalf("storage failure was hidden or blocked control progression: errors=%d summary=%+v",
			len(sink.storageFailures), result.Summary)
	}
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.RejectedRecords == 0 || stats.TotalBytes > limits.MaxTotalBytes {
		t.Fatalf("journal did not explicitly account for rejected telemetry within bounds: %+v", stats)
	}
	if _, err := journal.Flush(); err != nil {
		t.Fatal(err)
	}
	storageFaultCount := len(sink.storageFailures)
	longPolicy := policyWithDuration(t, 180)
	safetyConfig := dryConfig()
	safetyWithStorageFault, err := RunSimulation(safetyConfig, "closed_loop", SimulationOptions{
		PolicyData: longPolicy, TelemetrySink: sink,
	})
	if err != nil {
		t.Fatal(err)
	}
	safetyReference, err := RunSimulation(safetyConfig, "closed_loop", SimulationOptions{
		PolicyData: longPolicy, TelemetrySink: &MemoryTelemetrySink{},
	})
	if err != nil {
		t.Fatal(err)
	}
	stage3AssertControlMatches(t, safetyWithStorageFault, safetyReference)
	if safetyWithStorageFault.Summary.TelemetryFailureCount != safetyWithStorageFault.Summary.IntervalCount ||
		safetyWithStorageFault.Summary.SafetyRejectionCount == 0 {
		t.Fatalf("storage fault did not coexist with guarded control progression: %+v", safetyWithStorageFault.Summary)
	}
	for _, step := range safetyWithStorageFault.Records {
		if len(step.Commands) == 0 || len(step.SafetyRejections) == 0 || len(step.Executions) != 0 {
			t.Fatalf("unsafe command escaped the guard during storage failure at step %d: %+v", step.Step, step)
		}
	}
	t.Logf("IN03 baseline match: steps=%d watering=%d delivered_l=%.3f safety_rejections=%d; storage_errors=%d rejected=%d evicted=%d retained=%d total_bytes=%d/%d; safety probe steps=%d guarded=%d executions=0",
		result.Summary.IntervalCount, result.Summary.WateringEventCount, result.Summary.ActualDeliveredWaterL,
		result.Summary.SafetyRejectionCount, storageFaultCount, stats.RejectedRecords,
		stats.EvictedRecords, stats.RetainedRecords, stats.TotalBytes, limits.MaxTotalBytes,
		safetyWithStorageFault.Summary.IntervalCount, safetyWithStorageFault.Summary.SafetyRejectionCount)
}

func TestStage3IN04Reconnect(t *testing.T) {
	baseline := stage3Baseline(t)
	journal := stage3OpenJournal(t, compact.DefaultLocalJournalLimits())
	receiver := &stage3CapturedReceiver{
		receiver: compact.NewReceiver(compact.MaxPayloadBytes), codec: compact.JSONCodec{},
	}
	online := false
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if !online {
			http.Error(writer, "simulated offline receiver", http.StatusServiceUnavailable)
			return
		}
		receiver.ServeHTTP(writer, request)
	}))
	defer server.Close()
	var syncResults []compact.JournalSyncSummary
	sink := &stage3JournalSink{
		journal: journal, config: baseline.Config, syncInterval: 120,
		syncAt: func(step int) error {
			if step >= 240 {
				online = true
			}
			summary, err := stage3Sync(t, journal, server.URL+"/v1/telemetry")
			if err != nil {
				return err
			}
			syncResults = append(syncResults, summary)
			return nil
		},
	}
	result := stage3RunSimulation(t, sink)
	stage3AssertControlMatches(t, result, baseline)
	if len(sink.syncFailures) != 2 || result.Summary.TelemetryFailureCount != 2 ||
		!reflect.DeepEqual(sink.syncSteps, []int{119, 239, 359, 479}) ||
		len(syncResults) != 2 || stage3CountFaults(result, "telemetry_failure") != 2 {
		t.Fatalf("offline/reconnect schedule was not deterministic: failures=%d sync_steps=%v successes=%d summary=%+v",
			len(sink.syncFailures), sink.syncSteps, len(syncResults), result.Summary)
	}
	var acknowledged, requests uint64
	for _, summary := range syncResults {
		acknowledged += summary.Acknowledged
		requests += summary.RequestCount
	}
	if acknowledged != uint64(len(sink.records)) || len(sink.records) != 481 ||
		receiver.receiver.AcceptedCount() != uint64(len(sink.records)) ||
		!reflect.DeepEqual(receiver.records, sink.records) {
		t.Fatalf("reconnect changed retained identities/content or failed to acknowledge: summaries=%+v captured=%d local=%d",
			syncResults, len(receiver.records), len(sink.records))
	}
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.RetainedRecords != 0 || stats.AcknowledgementFiles != 0 {
		t.Fatalf("reconnect did not reclaim acknowledged telemetry: %+v", stats)
	}
	t.Logf("IN04 baseline match: steps=%d watering=%d delivered_l=%.3f safety_rejections=%d; offline_failures=%d steps=%v reconnect_acknowledged=%d requests=%d",
		result.Summary.IntervalCount, result.Summary.WateringEventCount, result.Summary.ActualDeliveredWaterL,
		result.Summary.SafetyRejectionCount, len(sink.syncFailures), sink.syncSteps,
		acknowledged, requests)
}

func TestStage3MinimalSchemaCompatibility(t *testing.T) {
	journal := stage3OpenJournal(t, compact.DefaultLocalJournalLimits())
	source := stage3Baseline(t).Records[0].Observation
	spatial := compact.SpatialContext{
		SiteID:  source.SpatialContext["site_id"].(string),
		Support: source.SpatialContext["support"].(string),
	}
	value := *source.Value
	observation := compact.Observation{
		Metric: source.Metric, Value: &value, Unit: source.Unit, Timestamp: source.Timestamp,
		ProviderID: source.ProviderID, SourceType: source.SourceType,
		QualityStatus: source.QualityStatus, SpatialContext: spatial,
		TemporalResolution: "PT15M",
	}
	appended, err := journal.Append(observation, compact.RetentionP3Routine)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := journal.Flush(); err != nil {
		t.Fatal(err)
	}
	records := stage3RetainedRecords(t, journal)
	if len(records) != 1 || records[0].ID != appended.Record.ID ||
		!reflect.DeepEqual(records[0].Observation, observation) {
		t.Fatalf("accepted retained record did not decode identically: got=%+v want=%+v",
			records, appended.Record)
	}
	metadata := compact.Metadata{
		DeviceID: journal.DeviceID(), ProviderID: observation.ProviderID,
		SourceType: observation.SourceType, SpatialContext: spatial,
		TemporalResolution: observation.TemporalResolution,
	}
	contentType, payload, err := compact.EncodeSyncPayload("grouped-json", metadata, records)
	if err != nil {
		t.Fatal(err)
	}
	receiver := compact.NewReceiver(compact.MaxPayloadBytes)
	server := httptest.NewServer(receiver)
	defer server.Close()
	request, err := http.NewRequest(http.MethodPost, server.URL+"/v1/telemetry", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("X-Telemetry-Format", "grouped-json")
	request.Header.Set("X-Format-Version", "1")
	request.Header.Set("X-Schema-Version", "999")
	request.Header.Set("X-Device-ID", metadata.DeviceID)
	request.Header.Set("X-Batch-ID", "unsupported-schema")
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnsupportedMediaType || receiver.AcceptedCount() != 0 {
		t.Fatalf("unsupported schema was not explicitly rejected: status=%d accepted=%d",
			response.StatusCode, receiver.AcceptedCount())
	}
	after := stage3RetainedRecords(t, journal)
	if len(after) != 1 || after[0].ID != records[0].ID {
		t.Fatalf("unsupported schema caused retained data to be reinterpreted or lost: before=%+v after=%+v",
			records, after)
	}
	t.Logf("schema compatibility: retained identity=%s decoded unchanged; unsupported schema response=%d; receiver accepted=%d",
		records[0].ID, response.StatusCode, receiver.AcceptedCount())
}
