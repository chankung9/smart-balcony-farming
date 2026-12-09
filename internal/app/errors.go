package app

import "errors"

var (
	ErrInvalidDevice     = errors.New("invalid or unauthorized device credential")
	ErrInvalidDeviceName = errors.New("invalid device name")
	ErrDeviceConflict    = errors.New("device identity conflict")
	ErrInvalidAdmin      = errors.New("invalid or unauthorized administrator credential")
)
