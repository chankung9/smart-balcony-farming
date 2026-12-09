package virtualnode

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"smart-balcony-farming/internal/contracts"
)

type eventOutbox struct {
	dir string
}

func newEventOutbox(dir string) (*eventOutbox, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create device event outbox: %w", err)
	}
	return &eventOutbox{dir: dir}, nil
}

func (o *eventOutbox) Store(messageID string, events []contracts.DeviceEvent) error {
	if len(events) == 0 {
		return nil
	}
	if _, err := uuid.Parse(messageID); err != nil {
		return fmt.Errorf("invalid event outbox message identity: %w", err)
	}
	data, err := json.Marshal(events)
	if err != nil {
		return fmt.Errorf("encode buffered device events: %w", err)
	}
	temp, err := os.CreateTemp(o.dir, ".event-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary event record: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("protect temporary event record: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write buffered device events: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("synchronize buffered device events: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close buffered device events: %w", err)
	}
	if err := os.Rename(tempPath, o.path(messageID)); err != nil {
		return fmt.Errorf("publish buffered device events: %w", err)
	}
	return nil
}

func (o *eventOutbox) Read(messageID string) ([]contracts.DeviceEvent, error) {
	data, err := os.ReadFile(o.path(messageID))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read buffered device events: %w", err)
	}
	var events []contracts.DeviceEvent
	if err := json.Unmarshal(data, &events); err != nil {
		return nil, fmt.Errorf("decode buffered device events: %w", err)
	}
	return events, nil
}

func (o *eventOutbox) Remove(messageID string) error {
	if err := os.Remove(o.path(messageID)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove acknowledged device events: %w", err)
	}
	return nil
}

func (o *eventOutbox) path(messageID string) string {
	return filepath.Join(o.dir, messageID+".json")
}
