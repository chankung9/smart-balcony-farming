package app

import "errors"

var (
	ErrInvalidDevice        = errors.New("invalid or unauthorized device credential")
	ErrInvalidDeviceName    = errors.New("invalid device name")
	ErrDeviceConflict       = errors.New("device identity conflict")
	ErrInvalidAdmin         = errors.New("invalid or unauthorized administrator credential")
	ErrMessageConflict      = errors.New("message identity was previously used for a different payload")
	ErrDesiredStateMissing  = errors.New("device has no desired state")
	ErrDeviceNotFound       = errors.New("device does not exist")
	ErrInvalidReport        = errors.New("reported state references an unknown desired revision")
	ErrInvalidPolicy        = errors.New("invalid policy")
	ErrInvalidConfiguration = errors.New("invalid node configuration")
	ErrInvalidReportedState = errors.New("invalid reported state")
	ErrInvalidQueryLimit    = errors.New("query limit is outside the supported range")
)
