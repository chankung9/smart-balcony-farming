package db

import (
	"bytes"
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"smart-balcony-farming/internal/app"
	"smart-balcony-farming/internal/contracts"
)

type MemoryDevices struct {
	mu      sync.Mutex
	devices map[string]contracts.Device
	hashes  map[string][]byte
}

func NewMemoryDevices() *MemoryDevices {
	return &MemoryDevices{
		devices: make(map[string]contracts.Device),
		hashes:  make(map[string][]byte),
	}
}

func (m *MemoryDevices) RegisterDevice(_ context.Context, name string, tokenHash []byte) (contracts.Device, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.devices {
		if existing.Name == name {
			return contracts.Device{}, app.ErrDeviceConflict
		}
	}
	id := uuid.NewString()
	device := contracts.Device{ID: id, Name: name, Status: "active", CreatedAt: time.Now().UTC()}
	m.devices[id] = device
	m.hashes[id] = append([]byte(nil), tokenHash...)
	return device, nil
}

func (m *MemoryDevices) AuthenticateDevice(_ context.Context, tokenHash []byte) (contracts.Device, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, storedHash := range m.hashes {
		if bytes.Equal(storedHash, tokenHash) {
			if device, ok := m.devices[id]; ok {
				return device, nil
			}
		}
	}
	return contracts.Device{}, app.ErrInvalidDevice
}
