package waterbalance

import (
	"fmt"
	"math"
)

// Config describes a homogeneous substrate volume; all water quantities are litres.
type Config struct {
	VolumeL       float64 `json:"volume_l"`
	AreaM2        float64 `json:"area_m2"`
	CapacityVWC   float64 `json:"capacity_vwc"`
	SaturationVWC float64 `json:"saturation_vwc"`
	InitialVWC    float64 `json:"initial_vwc"`
}

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

func (c Config) Validate() error {
	for _, x := range []float64{c.VolumeL, c.AreaM2, c.CapacityVWC, c.SaturationVWC, c.InitialVWC} {
		if !finite(x) {
			return fmt.Errorf("configuration must be finite")
		}
	}
	if c.VolumeL <= 0 || c.AreaM2 <= 0 || c.CapacityVWC <= 0 || c.CapacityVWC > c.SaturationVWC || c.SaturationVWC > 1 || c.InitialVWC < 0 || c.InitialVWC > c.SaturationVWC {
		return fmt.Errorf("invalid geometry or VWC bounds")
	}
	return nil
}

type Flux struct {
	IrrigationL float64 `json:"irrigation_l"`
	RainMM      float64 `json:"rain_mm"`
	ETMM        float64 `json:"et_demand_mm"`
}

type Balance struct {
	StartL      float64 `json:"start_l"`
	StorageL    float64 `json:"storage_l"`
	IrrigationL float64 `json:"irrigation_l"`
	RainL       float64 `json:"rain_l"`
	ETL         float64 `json:"et_l"`
	UnmetETL    float64 `json:"unmet_et_l"`
	DrainageL   float64 `json:"drainage_l"`
	OverflowL   float64 `json:"overflow_l"`
	ResidualL   float64 `json:"residual_l"`
	VWC         float64 `json:"vwc"`
}

// Step applies interval totals: input, saturation overflow, free drainage, then ET.
// Instant drainage is a deliberate bucket approximation, not a hydraulic solver.
func Step(c Config, storage float64, f Flux) (Balance, error) {
	b := Balance{}
	if err := c.Validate(); err != nil {
		return b, err
	}
	if !finite(storage) || storage < 0 || storage > c.VolumeL*c.SaturationVWC {
		return b, fmt.Errorf("invalid storage")
	}
	for _, x := range []float64{f.IrrigationL, f.RainMM, f.ETMM} {
		if !finite(x) || x < 0 {
			return b, fmt.Errorf("invalid forcing")
		}
	}
	b.StartL = storage
	b.IrrigationL = f.IrrigationL
	b.RainL = f.RainMM * c.AreaM2
	demand := f.ETMM * c.AreaM2
	wet := storage + b.IrrigationL + b.RainL
	if !finite(wet) || !finite(demand) {
		return Balance{}, fmt.Errorf("forcing overflow")
	}
	b.OverflowL = math.Max(0, wet-c.VolumeL*c.SaturationVWC)
	wet -= b.OverflowL
	b.DrainageL = math.Max(0, wet-c.VolumeL*c.CapacityVWC)
	wet -= b.DrainageL
	b.ETL = math.Min(wet, demand)
	b.UnmetETL = demand - b.ETL
	b.StorageL = wet - b.ETL
	b.VWC = b.StorageL / c.VolumeL
	b.ResidualL = b.StartL + b.IrrigationL + b.RainL - b.ETL - b.DrainageL - b.OverflowL - b.StorageL
	return b, nil
}
