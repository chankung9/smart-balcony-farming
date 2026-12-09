package virtualnode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	telemetry "compact-telemetry-poc"
	waterbalance "container-water-balance-poc/model"
	"smart-balcony-farming/internal/app"
	"smart-balcony-farming/internal/contracts"
)

type Options struct {
	Client        APIClient
	DataDirectory string
	StartAt       time.Time
	OnError       func(error)
	OnInterval    func(IntervalResult)
}

type IntervalResult struct {
	Step            int64
	Timestamp       time.Time
	Observation     contracts.Observation
	ActiveRevision  int64
	RequestedWaterL float64
	DeliveredWaterL float64
	WaterBalance    waterbalance.Balance
	Events          []contracts.DeviceEvent
}

type diskState struct {
	Desired   contracts.DesiredState `json:"desired"`
	StartAt   time.Time              `json:"start_at"`
	StepIndex int64                  `json:"step_index"`
	StorageL  float64                `json:"storage_l"`
	Safety    safetyState            `json:"safety"`
}

type safetyState struct {
	LastPumpEnd int64             `json:"last_pump_end"`
	HasPumpEnd  bool              `json:"has_pump_end"`
	Delivered   map[int64]float64 `json:"delivered_by_day"`
}

type Node struct {
	client     APIClient
	journal    *telemetry.LocalJournal
	outbox     *eventOutbox
	statePath  string
	startAt    time.Time
	active     contracts.DesiredState
	storageL   float64
	stepIndex  int64
	safety     *safetyGuard
	onError    func(error)
	onInterval func(IntervalResult)
	desired    chan contracts.DesiredState
	reports    chan contracts.ReportedState
	wake       chan struct{}
	mu         sync.Mutex
}

func New(options Options) (*Node, error) {
	if options.Client.BaseURL == "" || options.Client.DeviceID == "" || options.Client.Token == "" {
		return nil, fmt.Errorf("backend URL, registered device ID, and device token are required")
	}
	if options.DataDirectory == "" {
		return nil, fmt.Errorf("node data directory is required")
	}
	if err := os.MkdirAll(options.DataDirectory, 0o700); err != nil {
		return nil, fmt.Errorf("create node data directory: %w", err)
	}
	journal, err := telemetry.OpenLocalJournalForDevice(
		filepath.Join(options.DataDirectory, "telemetry"),
		options.Client.DeviceID,
		telemetry.PackedColumnarCodec{Delta: true},
		telemetry.DefaultLocalJournalLimits(),
	)
	if err != nil {
		return nil, fmt.Errorf("open durable telemetry journal: %w", err)
	}
	fail := func(openErr error) (*Node, error) {
		_ = journal.Close()
		return nil, openErr
	}
	outbox, err := newEventOutbox(filepath.Join(options.DataDirectory, "events"))
	if err != nil {
		return fail(err)
	}
	startAt := options.StartAt
	if startAt.IsZero() {
		startAt = time.Now().UTC().Truncate(time.Second)
	}
	node := &Node{
		client: options.Client, journal: journal, outbox: outbox,
		statePath: filepath.Join(options.DataDirectory, "active-state.json"),
		startAt:   startAt.UTC(), active: defaultDesiredState(),
		safety: newSafetyGuard(), onError: options.OnError, onInterval: options.OnInterval,
		desired: make(chan contracts.DesiredState, 1),
		reports: make(chan contracts.ReportedState, 8),
		wake:    make(chan struct{}, 1),
	}
	node.storageL = node.active.Configuration.Model.InitialVWC * node.active.Configuration.Model.VolumeL
	if err := node.loadState(); err != nil {
		return fail(err)
	}
	if err := node.saveState(); err != nil {
		return fail(fmt.Errorf("persist initial node state: %w", err))
	}
	return node, nil
}

func defaultDesiredState() contracts.DesiredState {
	return contracts.DesiredState{
		Policy: contracts.Policy{
			PolicyID: "soil-moisture-watering",
			Version:  "1.0.0",
			Parameters: map[string]float64{
				"dry_threshold": 0.3, "pump_duration_seconds": 120,
			},
			Rules: []contracts.PolicyRule{{
				ID: "water-when-dry",
				Condition: contracts.PolicyCondition{
					Metric: "soil_water_content", Operator: "<", Parameter: "dry_threshold",
				},
				Actions: []contracts.PolicyAction{{
					Actuator: "water_pump", DurationParameter: "pump_duration_seconds",
				}},
			}},
		},
		Configuration: contracts.NodeConfiguration{
			Model: contracts.WaterBalanceConfiguration{
				VolumeL: 10, AreaM2: 0.05, CapacityVWC: 0.45,
				SaturationVWC: 0.65, InitialVWC: 0.2,
			},
			StepMinutes: 15, ETMMDay: 6, FlowRateLPerMinute: 0.6,
			Safety: contracts.SafetyConfiguration{
				MaxPumpDurationSeconds: 120, MaxDailyDeliveredL: 1.2,
				MinimumCooldownMinutes: 60,
			},
			ProviderID: "virtual-node", SiteID: "balcony",
			SpatialSupport: "whole_container_soil_volume",
		},
	}
}

func (n *Node) Close() error {
	if _, err := n.journal.Flush(); err != nil {
		_ = n.journal.Close()
		return fmt.Errorf("flush telemetry journal: %w", err)
	}
	return n.journal.Close()
}

func (n *Node) DeviceID() string { return n.journal.DeviceID() }

func (n *Node) activeRevision() int64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.active.Revision
}

func (n *Node) Run(ctx context.Context, steps int, stepDelay time.Duration) error {
	if steps < 0 || stepDelay < 0 {
		return fmt.Errorf("step count and delay must be nonnegative")
	}
	n.refreshDesired(ctx)
	workerContext, stopWorker := context.WithCancel(ctx)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		n.syncLoop(workerContext)
	}()
	defer func() {
		stopWorker()
		<-workerDone
	}()

	for count := 0; steps == 0 || count < steps; count++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		n.activatePending()
		result, err := n.ProcessInterval()
		if err != nil {
			n.reportError(fmt.Errorf("local interval %d: %w", result.Step, err))
		}
		if n.onInterval != nil {
			n.onInterval(result)
		}
		select {
		case n.wake <- struct{}{}:
		default:
		}
		if stepDelay > 0 {
			timer := time.NewTimer(stepDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
	stopWorker()
	<-workerDone
	finalContext, cancelFinal := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancelFinal()
	for {
		select {
		case report := <-n.reports:
			if err := n.client.Report(finalContext, report); err != nil {
				n.reportError(fmt.Errorf("final reported-state synchronization: %w", err))
			}
		default:
			if _, err := n.client.SyncTelemetry(finalContext, n.journal, n.outbox); err != nil {
				n.reportError(fmt.Errorf("final telemetry synchronization: %w", err))
			}
			return nil
		}
	}
}

func (n *Node) ProcessInterval() (IntervalResult, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	configuration := n.active.Configuration
	interval := time.Duration(configuration.StepMinutes) * time.Minute
	maximumStep := int64((1<<63 - 1) / int64(interval))
	if n.stepIndex < 0 || n.stepIndex >= maximumStep {
		return IntervalResult{Step: n.stepIndex}, fmt.Errorf("logical step counter is exhausted")
	}
	at := n.startAt.Add(time.Duration(n.stepIndex) * interval)
	result := IntervalResult{
		Step: n.stepIndex, Timestamp: at, ActiveRevision: n.active.Revision,
		Events: make([]contracts.DeviceEvent, 0),
	}
	observation, err := (GoObservationProvider{
		ProviderID: configuration.ProviderID, SiteID: configuration.SiteID,
		Support: configuration.SpatialSupport,
	}).Observe(n.storageL/modelVolume(configuration), at, configuration.StepMinutes)
	if err != nil {
		return result, err
	}
	result.Observation = observation
	elapsed := time.Duration(n.stepIndex) * interval
	requested, delivered := 0.0, 0.0
	for _, action := range evaluate(n.active.Policy, observation) {
		requested += float64(action.DurationSecond) * configuration.FlowRateLPerMinute / 60
		if err := n.safety.check(configuration, observation, action, elapsed, interval); err != nil {
			result.Events = append(result.Events, contracts.DeviceEvent{
				EventType: "safety_rejection", OccurredAt: at,
				Payload: map[string]any{"rule_id": action.RuleID, "reason": err.Error()},
			})
			continue
		}
		actualSeconds := action.DurationSecond
		deliveredForAction := float64(actualSeconds) * configuration.FlowRateLPerMinute / 60
		delivered += deliveredForAction
		n.safety.record(configuration, elapsed, actualSeconds, deliveredForAction)
		result.Events = append(result.Events, contracts.DeviceEvent{
			EventType: "actuation_simulated", OccurredAt: at,
			Payload: map[string]any{
				"rule_id": action.RuleID, "actuator": action.Actuator,
				"requested_duration_seconds": action.DurationSecond,
				"actual_duration_seconds":    actualSeconds,
				"delivered_water_l":          deliveredForAction, "status": "completed",
			},
		})
	}
	balance, err := waterbalance.Step(waterModel(configuration), n.storageL, waterbalance.Flux{
		IrrigationL: delivered,
		RainMM:      configuration.RainMMDay * float64(configuration.StepMinutes) / 1440,
		ETMM:        configuration.ETMMDay * float64(configuration.StepMinutes) / 1440,
	})
	if err != nil {
		return result, fmt.Errorf("advance local water balance: %w", err)
	}
	n.storageL = balance.StorageL
	n.stepIndex++
	result.RequestedWaterL = requested
	result.DeliveredWaterL = delivered
	result.WaterBalance = balance

	recordObservation := telemetry.Observation{
		Metric: observation.Metric, Value: observation.Value, Unit: observation.Unit,
		Timestamp: observation.Timestamp, ProviderID: observation.ProviderID,
		SourceType: observation.SourceType, QualityStatus: observation.QualityStatus,
		SpatialContext: telemetry.SpatialContext{
			SiteID: configuration.SiteID, Support: configuration.SpatialSupport,
		},
		TemporalResolution: observation.TemporalResolution,
	}
	priority := telemetry.RetentionP3Routine
	if len(result.Events) > 0 {
		priority = telemetry.RetentionP2Actuator
	}
	record, appendErr := n.journal.Append(recordObservation, priority)
	if appendErr != nil {
		return result, fmt.Errorf("append local telemetry: %w", appendErr)
	}
	if _, err := n.journal.Flush(); err != nil {
		return result, fmt.Errorf("make local telemetry durable: %w", err)
	}
	if err := n.outbox.Store(record.Record.ID, result.Events); err != nil {
		return result, err
	}
	if err := n.saveState(); err != nil {
		return result, fmt.Errorf("persist autonomous node state: %w", err)
	}
	return result, nil
}

func (n *Node) refreshDesired(ctx context.Context) {
	requestContext, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	state, err := n.client.Desired(requestContext)
	if err != nil {
		if apiError, ok := err.(APIError); ok && apiError.StatusCode == 404 {
			return
		}
		n.reportError(fmt.Errorf("initial desired-state synchronization: %w", err))
		return
	}
	previousRevision := n.activeRevision()
	if err := n.activate(state); err != nil {
		n.reportError(err)
		return
	}
	if state.Revision <= previousRevision {
		n.enqueueActiveReport()
	}
}

func (n *Node) activatePending() {
	select {
	case state := <-n.desired:
		if err := n.activate(state); err != nil {
			n.reportError(err)
		}
	default:
	}
}

func (n *Node) activate(state contracts.DesiredState) error {
	n.mu.Lock()
	currentRevision := n.active.Revision
	currentStorage := n.storageL
	n.mu.Unlock()
	if state.Revision <= currentRevision {
		return nil
	}
	if state.PolicyVersion < 1 || state.ConfigurationVersion < 1 {
		return fmt.Errorf("desired state has invalid version references")
	}
	if err := state.Policy.Validate(); err != nil {
		return fmt.Errorf("reject desired policy revision %d: %w", state.Revision, err)
	}
	if err := app.ValidateConfiguration(state.Configuration); err != nil {
		return fmt.Errorf("reject desired configuration revision %d: %w", state.Revision, err)
	}
	if currentStorage > state.Configuration.Model.VolumeL*state.Configuration.Model.SaturationVWC {
		return fmt.Errorf("reject desired revision %d: current water storage exceeds its safe model bound", state.Revision)
	}
	if err := n.journal.UpdateProtectedReferences(
		fmt.Sprintf("policy:%d", state.PolicyVersion),
		fmt.Sprintf("configuration:%d", state.ConfigurationVersion),
	); err != nil {
		return fmt.Errorf("protect active policy/configuration references: %w", err)
	}
	n.mu.Lock()
	n.active = state
	saveErr := n.saveState()
	n.mu.Unlock()
	if saveErr != nil {
		return fmt.Errorf("persist activated desired state: %w", saveErr)
	}
	n.enqueueReport(state)
	return nil
}

func (n *Node) enqueueActiveReport() {
	n.mu.Lock()
	state := n.active
	n.mu.Unlock()
	n.enqueueReport(state)
}

func (n *Node) enqueueReport(state contracts.DesiredState) {
	if state.Revision < 1 {
		return
	}
	report := contracts.ReportedState{
		DesiredRevision: state.Revision, PolicyVersion: state.PolicyVersion,
		ConfigurationVersion: state.ConfigurationVersion,
		ActivePolicyVersion:  state.Policy.Version,
		ActiveConfiguration:  fmt.Sprint(state.ConfigurationVersion),
		ReportedAt:           time.Now().UTC(), Status: "running",
	}
	select {
	case n.reports <- report:
	default:
		n.reportError(fmt.Errorf("reported-state queue is full; latest state will be reported on reconnect"))
	}
}

func (n *Node) syncLoop(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	attempt := 0
	var pendingReports []contracts.ReportedState
	for {
		select {
		case <-ctx.Done():
			return
		case report := <-n.reports:
			pendingReports = append(pendingReports, report)
		case <-n.wake:
		case <-ticker.C:
		}

		syncContext, cancel := context.WithTimeout(ctx, 4*time.Second)
		state, desiredErr := n.client.Desired(syncContext)
		if desiredErr == nil && state.Revision > n.activeRevision() {
			select {
			case n.desired <- state:
			default:
				select {
				case <-n.desired:
				default:
				}
				select {
				case n.desired <- state:
				default:
				}
			}
		} else if desiredErr != nil {
			if apiError, ok := desiredErr.(APIError); !ok || apiError.StatusCode != 404 {
				n.reportError(fmt.Errorf("desired-state synchronization: %w", desiredErr))
			}
		}
		if len(pendingReports) > 0 {
			if err := n.client.Report(syncContext, pendingReports[0]); err != nil {
				n.reportError(fmt.Errorf("reported-state synchronization: %w", err))
				desiredErr = err
			} else {
				pendingReports = pendingReports[1:]
			}
		}
		_, telemetryErr := n.client.SyncTelemetry(syncContext, n.journal, n.outbox)
		cancel()
		if telemetryErr != nil {
			n.reportError(fmt.Errorf("telemetry synchronization: %w", telemetryErr))
		}
		err := desiredErr
		if err == nil {
			err = telemetryErr
		}
		if err != nil {
			attempt++
			delay := retryDelay(attempt, err)
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case report := <-n.reports:
				pendingReports = append(pendingReports, report)
				timer.Stop()
			case <-timer.C:
			}
		} else {
			attempt = 0
		}
	}
}

func (n *Node) loadState() error {
	data, err := os.ReadFile(n.statePath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read active node state: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var state diskState
	if err := decoder.Decode(&state); err != nil {
		return fmt.Errorf("decode active node state: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("active node state must contain one JSON document")
	}
	if state.StartAt.IsZero() || state.StepIndex < 0 || math.IsNaN(state.StorageL) || math.IsInf(state.StorageL, 0) {
		return fmt.Errorf("active node state contains invalid clock or water storage")
	}
	if err := state.Desired.Policy.Validate(); err != nil {
		return fmt.Errorf("persisted active policy is invalid: %w", err)
	}
	if err := app.ValidateConfiguration(state.Desired.Configuration); err != nil {
		return fmt.Errorf("persisted active configuration is invalid: %w", err)
	}
	model := state.Desired.Configuration.Model
	if state.StorageL < 0 || state.StorageL > model.VolumeL*model.SaturationVWC {
		return fmt.Errorf("persisted water storage exceeds the active model bounds")
	}
	if state.Safety.Delivered == nil {
		state.Safety.Delivered = make(map[int64]float64)
	}
	if state.Safety.LastPumpEnd < 0 {
		return fmt.Errorf("persisted safety state has an invalid pump end time")
	}
	for day, delivered := range state.Safety.Delivered {
		if day < 0 || math.IsNaN(delivered) || math.IsInf(delivered, 0) || delivered < 0 {
			return fmt.Errorf("persisted daily delivery safety state is invalid")
		}
	}
	maximumStep := int64((1<<63 - 1) / int64(time.Duration(state.Desired.Configuration.StepMinutes)*time.Minute))
	if state.StepIndex > maximumStep {
		return fmt.Errorf("persisted logical step counter is exhausted")
	}
	n.active, n.startAt = state.Desired, state.StartAt.UTC()
	n.stepIndex, n.storageL = state.StepIndex, state.StorageL
	n.safety.lastPumpEnd = time.Duration(state.Safety.LastPumpEnd)
	n.safety.hasPumpEnd = state.Safety.HasPumpEnd
	n.safety.deliveredByDay = state.Safety.Delivered
	return nil
}

func (n *Node) saveState() error {
	state := diskState{
		Desired: n.active, StartAt: n.startAt, StepIndex: n.stepIndex, StorageL: n.storageL,
		Safety: safetyState{
			LastPumpEnd: int64(n.safety.lastPumpEnd), HasPumpEnd: n.safety.hasPumpEnd,
			Delivered: n.safety.deliveredByDay,
		},
	}
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode active node state: %w", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(n.statePath), ".state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary active state: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("protect active node state: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write active node state: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("synchronize active node state: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close active node state: %w", err)
	}
	if err := os.Rename(tempPath, n.statePath); err != nil {
		return fmt.Errorf("publish active node state: %w", err)
	}
	return nil
}

func (n *Node) reportError(err error) {
	if n.onError != nil {
		n.onError(err)
	}
}

func modelVolume(configuration contracts.NodeConfiguration) float64 {
	return configuration.Model.VolumeL
}
