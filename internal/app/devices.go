package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"smart-balcony-farming/internal/contracts"
	"strings"
	"unicode/utf8"
)

type DeviceRepository interface {
	RegisterDevice(ctx context.Context, name string, tokenHash []byte) (contracts.Device, error)
	AuthenticateDevice(ctx context.Context, tokenHash []byte) (contracts.Device, error)
}

type DeviceService struct {
	repository DeviceRepository
}

func NewDeviceService(repository DeviceRepository) *DeviceService {
	return &DeviceService{repository: repository}
}

func (s *DeviceService) Register(ctx context.Context, name string) (contracts.Device, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || strings.ContainsRune(name, '\x00') {
		return contracts.Device{}, "", ErrInvalidDeviceName
	}
	token, err := secureToken()
	if err != nil {
		return contracts.Device{}, "", err
	}
	hash := sha256.Sum256([]byte(token))
	device, err := s.repository.RegisterDevice(ctx, name, hash[:])
	if err != nil {
		return contracts.Device{}, "", err
	}
	return device, token, nil
}

func (s *DeviceService) Authenticate(ctx context.Context, bearer string) (contracts.Device, error) {
	token := strings.TrimSpace(strings.TrimPrefix(bearer, "Bearer "))
	if token == "" {
		return contracts.Device{}, ErrInvalidDevice
	}
	hash := sha256.Sum256([]byte(token))
	return s.repository.AuthenticateDevice(ctx, hash[:])
}

func secureToken() (string, error) {
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(random), nil
}
