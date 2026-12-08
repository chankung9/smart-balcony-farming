package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	compact "compact-telemetry-poc"
)

type compactTelemetryFaultSink struct {
	mode         string
	journal      *compact.Journal
	journalPath  string
	client       compact.SyncClient
	endpoint     string
	scheduler    *compact.LogicalScheduler
	attempts     int
	nextSequence uint64
}

type deadlineRoundTripper struct{}

func (deadlineRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, context.DeadlineExceeded
}

func (s *compactTelemetryFaultSink) Publish(record TelemetryRecord) error {
	if s.mode == "corruption" {
		path := filepath.Join(s.journalDirectory(), "segment-00000000000000000001.log")
		if err := os.WriteFile(path, []byte{0x01, 0x02}, 0o600); err != nil {
			return err
		}
		recovered, err := compact.OpenJournal(s.journalDirectory(), 1<<20)
		if err != nil {
			return err
		}
		if recovered.Recovery().Corrupted == 0 {
			return fmt.Errorf("injected corruption was not detected")
		}
		return fmt.Errorf("journal recovery reported corrupted telemetry")
	}
	if s.mode == "write-failure" {
		if s.nextSequence == 0 {
			s.nextSequence = 1
		}
		path := filepath.Join(s.journalDirectory(), fmt.Sprintf("segment-%020d.log", s.nextSequence))
		if err := os.Mkdir(path, 0o700); err != nil && !os.IsExist(err) {
			return err
		}
		s.nextSequence++
	}
	observation := compact.Observation{
		Metric: record.Observation.Metric, Value: record.Observation.Value, Unit: record.Observation.Unit,
		Timestamp: record.Observation.Timestamp, ProviderID: record.Observation.ProviderID,
		SourceType: record.Observation.SourceType, QualityStatus: record.Observation.QualityStatus,
		SpatialContext: compact.SpatialContext{
			SiteID:  record.Observation.SpatialContext["site_id"].(string),
			Support: record.Observation.SpatialContext["support"].(string),
		},
		TemporalResolution: record.Observation.TemporalResolution,
	}
	queued, err := s.journal.Enqueue(observation, compact.PriorityNormal)
	if err != nil {
		return fmt.Errorf("local journal enqueue: %w", err)
	}
	if s.mode == "offline" || s.mode == "timeout" {
		contentType, payload, err := compact.EncodeSyncPayload(
			"jsonl", compact.Metadata{
				DeviceID: s.journal.DeviceID(), ProviderID: observation.ProviderID,
				SourceType: observation.SourceType, SpatialContext: observation.SpatialContext,
				TemporalResolution: observation.TemporalResolution,
			}, []compact.Record{queued},
		)
		if err != nil {
			return err
		}
		result, err := s.client.SendWithRetry(
			context.Background(), s.endpoint,
			compact.SyncRequest{
				Format: "jsonl", ContentType: contentType, DeviceID: s.journal.DeviceID(),
				BatchID: fmt.Sprintf("simulation-step-%d", record.Step), Payload: payload,
			},
			compact.RetryPolicy{MaxAttempts: 3, BaseDelay: 10 * time.Millisecond, MaxDelay: 50 * time.Millisecond, Seed: int64(record.Step)},
			s.scheduler,
		)
		s.attempts += result.Attempts
		if err != nil {
			return fmt.Errorf("bounded synchronization retry failed: %w", err)
		}
	}
	return nil
}

func (s *compactTelemetryFaultSink) journalDirectory() string {
	return s.journalPath
}

func TestCompactTelemetryFaultsDoNotBlockClosedLoopAutomation(t *testing.T) {
	tests := []struct {
		name string
		mode string
	}{
		{name: "storage capacity failure", mode: "diskfull"},
		{name: "filesystem write error", mode: "write-failure"},
		{name: "corrupt storage recovery", mode: "corruption"},
		{name: "offline receiver and bounded retries", mode: "offline"},
		{name: "HTTP timeout and bounded retries", mode: "timeout"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			capacity := int64(1 << 20)
			if test.mode == "diskfull" {
				capacity = 1
			}
			journal, err := compact.OpenJournal(dir, capacity)
			if err != nil {
				t.Fatal(err)
			}
			var endpoint string
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				http.Error(writer, "simulated offline receiver", http.StatusServiceUnavailable)
			}))
			defer server.Close()
			if test.mode == "offline" {
				endpoint = server.URL + "/v1/telemetry"
			}
			client := compact.SyncClient{}
			if test.mode == "timeout" {
				client.HTTPClient = &http.Client{Transport: deadlineRoundTripper{}}
			}
			sink := &compactTelemetryFaultSink{
				mode: test.mode, journal: journal, journalPath: dir, endpoint: endpoint,
				client: client, scheduler: &compact.LogicalScheduler{},
			}
			result, err := RunSimulation(dryConfig(), "closed_loop", SimulationOptions{
				PolicyData: fixture(t, "policy.json"), TelemetrySink: sink,
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.Summary.IntervalCount != 8 || result.Summary.TelemetryFailureCount != 8 {
				t.Fatalf("telemetry faults changed the simulation: %+v", result.Summary)
			}
			if result.Records[0].ActivePolicyVersion != "1.0.0" ||
				len(result.Records[0].Decisions) == 0 || len(result.Records[0].Executions) == 0 ||
				result.Records[0].ActualDeliveredL <= 0 {
				t.Fatalf("policy or actuator stopped under telemetry fault: %+v", result.Records[0])
			}
			if test.mode == "offline" || test.mode == "timeout" {
				if sink.attempts != 24 || len(sink.scheduler.Delays) != 16 {
					t.Fatalf("retry schedule was not bounded: attempts=%d delays=%d", sink.attempts, len(sink.scheduler.Delays))
				}
			}
			if test.mode == "diskfull" || test.mode == "write-failure" {
				if len(journal.Recovery().Losses) == 0 {
					t.Fatal("storage failure did not produce explicit loss reporting")
				}
			}
			longPolicy := policyWithDuration(t, 180)
			safetyResult, err := RunSimulation(dryConfig(), "closed_loop", SimulationOptions{
				PolicyData: longPolicy, TelemetrySink: sink,
			})
			if err != nil {
				t.Fatal(err)
			}
			if safetyResult.Summary.IntervalCount != 8 || safetyResult.Summary.SafetyRejectionCount == 0 ||
				len(safetyResult.Records[0].Executions) != 0 {
				t.Fatalf("safety guard did not operate during telemetry failure: %+v", safetyResult.Summary)
			}
		})
	}
}
