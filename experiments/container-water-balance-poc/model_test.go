package main

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"testing"
)

func config() Config { return Config{10, .05, .45, .65, .4} }
func closeTo(t *testing.T, a, b float64) {
	t.Helper()
	if math.Abs(a-b) > 1e-10 {
		t.Fatalf("got %.15g want %.15g", a, b)
	}
}
func experiment(t *testing.T) Experiment {
	t.Helper()
	raw, err := os.ReadFile("scenarios.json")
	if err != nil {
		t.Fatal(err)
	}
	var e Experiment
	if err = json.Unmarshal(raw, &e); err != nil {
		t.Fatal(err)
	}
	return e
}
func TestAnalyticalDryingAndUnits(t *testing.T) {
	b, err := Step(config(), 4, Flux{0, 2, 6})
	if err != nil {
		t.Fatal(err)
	}
	closeTo(t, b.RainL, .1)
	closeTo(t, b.ETL, .3)
	closeTo(t, b.StorageL, 3.8)
	closeTo(t, b.VWC, .38)
}
func TestDrainageOverflowAndDryLimit(t *testing.T) {
	b, err := Step(config(), 4, Flux{5, 0, 0})
	if err != nil {
		t.Fatal(err)
	}
	closeTo(t, b.OverflowL, 2.5)
	closeTo(t, b.DrainageL, 2)
	closeTo(t, b.StorageL, 4.5)
	b, err = Step(config(), .1, Flux{0, 0, 6})
	if err != nil {
		t.Fatal(err)
	}
	closeTo(t, b.StorageL, 0)
	closeTo(t, b.ETL, .1)
	closeTo(t, b.UnmetETL, .2)
}
func TestConservationAndBounds(t *testing.T) {
	for _, storage := range []float64{0, .001, 2, 4.5, 6.5} {
		for _, irrigation := range []float64{0, .1, 5, 100} {
			for _, rain := range []float64{0, 10, 100} {
				for _, et := range []float64{0, 6, 1000} {
					b, err := Step(config(), storage, Flux{irrigation, rain, et})
					if err != nil {
						t.Fatal(err)
					}
					closeTo(t, b.StorageL-storage, irrigation+rain*.05-b.ETL-b.DrainageL-b.OverflowL)
					closeTo(t, b.ETL+b.UnmetETL, et*.05)
					if b.StorageL < 0 || b.StorageL > 4.5 || b.VWC < 0 || b.VWC > .45 {
						t.Fatal(b)
					}
				}
			}
		}
	}
}
func TestInvalidInputs(t *testing.T) {
	for _, x := range []float64{-1, math.NaN(), math.Inf(1)} {
		for i := 0; i < 3; i++ {
			f := Flux{}
			if i == 0 {
				f.IrrigationL = x
			}
			if i == 1 {
				f.RainMM = x
			}
			if i == 2 {
				f.ETMM = x
			}
			if _, err := Step(config(), 4, f); err == nil {
				t.Fatal("accepted forcing", f)
			}
		}
		if _, err := Step(config(), x, Flux{}); err == nil {
			t.Fatal("accepted storage")
		}
	}
	for i := 0; i < 5; i++ {
		for _, x := range []float64{-1, math.NaN(), math.Inf(1)} {
			c := config()
			fields := []*float64{&c.VolumeL, &c.AreaM2, &c.CapacityVWC, &c.SaturationVWC, &c.InitialVWC}
			*fields[i] = x
			if c.Validate() == nil {
				t.Fatal("accepted config", c)
			}
		}
	}
	for _, c := range []Config{{0, .05, .45, .65, .4}, {10, 0, .45, .65, .4}, {10, .05, .7, .65, .4}, {10, .05, .45, 1.1, .4}, {10, .05, .45, .65, .7}} {
		if c.Validate() == nil {
			t.Fatal(c)
		}
	}
	if _, err := Step(config(), 7, Flux{}); err == nil {
		t.Fatal("over saturation")
	}
	if _, err := Step(config(), 4, Flux{math.MaxFloat64, math.MaxFloat64, 0}); err == nil {
		t.Fatal("overflow accepted")
	}
}
func TestScenariosAndTimeSteps(t *testing.T) {
	e := experiment(t)
	runs := []Run{}
	for _, s := range e.Scenarios {
		a, err := Simulate(e, s)
		if err != nil {
			t.Fatal(err)
		}
		b, err := Simulate(e, s)
		if err != nil || !reflect.DeepEqual(a, b) {
			t.Fatal("not deterministic")
		}
		budget := e.Config.InitialVWC * e.Config.VolumeL
		for _, r := range a.Records {
			budget += r.IrrigationL + r.RainL - r.ETL - r.DrainageL - r.OverflowL
			closeTo(t, budget, r.StorageL)
			closeTo(t, r.ResidualL, 0)
		}
		runs = append(runs, a)
	}
	for i, want := range []float64{.25, .35, .39, .1, .35} {
		rows := runs[i].Records
		closeTo(t, rows[len(rows)-1].VWC, want)
	}
	for i, r := range runs[1].Records {
		closeTo(t, r.VWC, runs[4].Records[i*4+3].VWC)
	}
	// Rain forcing is a rate, not a fixed amount added per step.
	s := e.Scenarios[0]
	s.RainMMDay = 2
	a, _ := Simulate(e, s)
	s.StepMinutes = 15
	b, _ := Simulate(e, s)
	closeTo(t, a.Records[len(a.Records)-1].StorageL, b.Records[len(b.Records)-1].StorageL)
}
func TestInvalidTimeGrid(t *testing.T) {
	e := experiment(t)
	for _, minutes := range []int{0, -1, 7, 1441} {
		s := e.Scenarios[1]
		s.StepMinutes = minutes
		if _, err := Simulate(e, s); err == nil {
			t.Fatal(minutes)
		}
	}
	s := e.Scenarios[1]
	s.StepMinutes = 90
	s.Irrigation = []Event{{1, 1}}
	if _, err := Simulate(e, s); err == nil {
		t.Fatal("unaligned")
	}
	for _, event := range []Event{{-1, 1}, {120, 1}, {24, -1}, {24, math.NaN()}} {
		s = e.Scenarios[1]
		s.Irrigation = []Event{event}
		if _, err := Simulate(e, s); err == nil {
			t.Fatal(event)
		}
	}
	s = e.Scenarios[0]
	e.Start = "2026-01-01"
	if _, err := Simulate(e, s); err == nil {
		t.Fatal("timestamp")
	}
}
func TestTimeStepLimitation(t *testing.T) {
	// Aggregating continuous rain into a single pulse changes the loss partition.
	c := config()
	coarse, _ := Step(c, 4, Flux{0, 100, 0})
	storage := 4.
	overflow := 0.
	drain := 0.
	for i := 0; i < 4; i++ {
		b, _ := Step(c, storage, Flux{0, 25, 0})
		storage = b.StorageL
		overflow += b.OverflowL
		drain += b.DrainageL
	}
	closeTo(t, storage, coarse.StorageL)
	closeTo(t, overflow+drain, coarse.OverflowL+coarse.DrainageL)
	if overflow == coarse.OverflowL {
		t.Fatal("expected partition sensitivity")
	}
}
