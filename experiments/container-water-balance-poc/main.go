package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"
)

type Event struct {
	Hour   int     `json:"hour"`
	Litres float64 `json:"litres"`
}
type Scenario struct {
	Name        string  `json:"name"`
	StepMinutes int     `json:"step_minutes"`
	ETMMDay     float64 `json:"et_mm_day"`
	RainMMDay   float64 `json:"rain_mm_day"`
	Irrigation  []Event `json:"irrigation"`
}
type Experiment struct {
	Config    Config     `json:"config"`
	Start     string     `json:"start"`
	Hours     int        `json:"hours"`
	Scenarios []Scenario `json:"scenarios"`
}
type Record struct {
	Timestamp string `json:"timestamp"`
	Balance
}
type Run struct {
	Scenario Scenario `json:"scenario"`
	Config   Config   `json:"config"`
	Records  []Record `json:"records"`
}

func Simulate(e Experiment, s Scenario) (Run, error) {
	r := Run{Scenario: s, Config: e.Config}
	if err := e.Config.Validate(); err != nil {
		return r, err
	}
	start, err := time.Parse(time.RFC3339, e.Start)
	if err != nil {
		return r, err
	}
	if e.Hours <= 0 || e.Hours > 8760 || s.Name == "" || s.StepMinutes <= 0 || s.StepMinutes > 1440 || e.Hours*60%s.StepMinutes != 0 || !finite(s.ETMMDay) || s.ETMMDay < 0 || !finite(s.RainMMDay) || s.RainMMDay < 0 {
		return r, fmt.Errorf("invalid scenario or time grid")
	}
	events := map[int]float64{}
	for _, v := range s.Irrigation {
		if v.Hour < 0 || v.Hour >= e.Hours || v.Hour*60%s.StepMinutes != 0 || !finite(v.Litres) || v.Litres < 0 {
			return r, fmt.Errorf("invalid or unaligned irrigation event")
		}
		events[v.Hour*60] += v.Litres
	}
	storage := e.Config.InitialVWC * e.Config.VolumeL
	for minute := 0; minute < e.Hours*60; minute += s.StepMinutes {
		days := float64(s.StepMinutes) / 1440
		b, err := Step(e.Config, storage, Flux{events[minute], s.RainMMDay * days, s.ETMMDay * days})
		if err != nil {
			return r, err
		}
		storage = b.StorageL
		r.Records = append(r.Records, Record{start.Add(time.Duration(minute+s.StepMinutes) * time.Minute).Format(time.RFC3339), b})
	}
	return r, nil
}
func execute() error {
	if len(os.Args) != 2 {
		return fmt.Errorf("usage: go run . scenarios.json")
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		return err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	var e Experiment
	if err = d.Decode(&e); err != nil {
		return err
	}
	var extra any
	if err = d.Decode(&extra); err != io.EOF {
		return fmt.Errorf("expected one JSON document")
	}
	if len(e.Scenarios) == 0 {
		return fmt.Errorf("no scenarios")
	}
	runs := []Run{}
	seen := map[string]bool{}
	for _, s := range e.Scenarios {
		if seen[s.Name] {
			return fmt.Errorf("duplicate scenario")
		}
		seen[s.Name] = true
		r, err := Simulate(e, s)
		if err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
		runs = append(runs, r)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(runs)
}
func main() {
	if err := execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
