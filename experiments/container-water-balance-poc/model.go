package main

import (
	"math"

	"container-water-balance-poc/model"
)

type Config struct {
	VolumeL       float64 `json:"volume_l"`
	AreaM2        float64 `json:"area_m2"`
	CapacityVWC   float64 `json:"capacity_vwc"`
	SaturationVWC float64 `json:"saturation_vwc"`
	InitialVWC    float64 `json:"initial_vwc"`
}

func (c Config) Validate() error {
	return waterbalance.Config{
		VolumeL: c.VolumeL, AreaM2: c.AreaM2, CapacityVWC: c.CapacityVWC,
		SaturationVWC: c.SaturationVWC, InitialVWC: c.InitialVWC,
	}.Validate()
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

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

func Step(c Config, storage float64, f Flux) (Balance, error) {
	modelBalance, err := waterbalance.Step(
		waterbalance.Config{
			VolumeL: c.VolumeL, AreaM2: c.AreaM2, CapacityVWC: c.CapacityVWC,
			SaturationVWC: c.SaturationVWC, InitialVWC: c.InitialVWC,
		},
		storage,
		waterbalance.Flux{IrrigationL: f.IrrigationL, RainMM: f.RainMM, ETMM: f.ETMM},
	)
	if err != nil {
		return Balance{}, err
	}
	return Balance{
		StartL: modelBalance.StartL, StorageL: modelBalance.StorageL,
		IrrigationL: modelBalance.IrrigationL, RainL: modelBalance.RainL,
		ETL: modelBalance.ETL, UnmetETL: modelBalance.UnmetETL,
		DrainageL: modelBalance.DrainageL, OverflowL: modelBalance.OverflowL,
		ResidualL: modelBalance.ResidualL, VWC: modelBalance.VWC,
	}, nil
}
