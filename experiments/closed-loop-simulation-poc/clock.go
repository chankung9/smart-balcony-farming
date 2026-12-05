package main

import (
	"fmt"
	"time"
)

type LogicalClock struct {
	Start    time.Time
	Interval time.Duration
	Steps    int
}

func NewLogicalClock(start string, durationHours, stepMinutes int) (LogicalClock, error) {
	clock := LogicalClock{}
	parsedStart, err := time.Parse(time.RFC3339, start)
	if err != nil {
		return clock, fmt.Errorf("parse simulation start: %w", err)
	}
	if durationHours <= 0 || durationHours > 8760 || stepMinutes <= 0 || stepMinutes > 1440 ||
		durationHours*60%stepMinutes != 0 {
		return clock, fmt.Errorf("invalid simulation duration or time step")
	}
	clock = LogicalClock{
		Start:    parsedStart,
		Interval: time.Duration(stepMinutes) * time.Minute,
		Steps:    durationHours * 60 / stepMinutes,
	}
	return clock, nil
}

func (c LogicalClock) At(step int) (time.Time, error) {
	if step < 0 || step >= c.Steps {
		return time.Time{}, fmt.Errorf("logical step %d is outside [0,%d)", step, c.Steps)
	}
	return c.Start.Add(time.Duration(step) * c.Interval), nil
}

func (c LogicalClock) Timestamp(step int) (string, error) {
	at, err := c.At(step)
	if err != nil {
		return "", err
	}
	return at.Format(time.RFC3339), nil
}

func (c LogicalClock) Resolution() string {
	minutes := int(c.Interval / time.Minute)
	if minutes%60 == 0 {
		return fmt.Sprintf("PT%dH", minutes/60)
	}
	return fmt.Sprintf("PT%dM", minutes)
}
