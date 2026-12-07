package telemetry

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// BlockStoreLimits bounds the experimental append-only segment store.
type BlockStoreLimits struct {
	MaxBlockRecords int
	MaxBlockBytes   int
	MaxSegmentBytes int64
	MaxSegments     int
	MaxStorageBytes int64
}

type BlockStoreStats struct {
	Segments     int
	Blocks       uint64
	Observations uint64
	PayloadBytes int64
	FrameBytes   int64
	CodecIDBytes int64
	StoredBytes  int64
}

// BlockStore is an append-only prototype; it does not implement retention or acknowledgements.
type BlockStore struct {
	mu       sync.Mutex
	dir      string
	codec    Codec
	limits   BlockStoreLimits
	paths    []string
	used     int64
	file     *os.File
	fileSize int64
	stats    BlockStoreStats
	failed   bool
	closed   bool
}

func OpenBlockStore(dir string, codec Codec, limits BlockStoreLimits) (*BlockStore, error) {
	if codec == nil || codec.Name() == "" || len(codec.Name()) > 255 {
		return nil, fmt.Errorf("a named codec is required")
	}
	if limits.MaxBlockRecords < 1 || limits.MaxBlockRecords > MaxBlockRecords ||
		limits.MaxBlockBytes < 1 || limits.MaxBlockBytes > MaxPayloadBytes ||
		limits.MaxSegmentBytes < segmentFrameHeaderBytes+2 ||
		limits.MaxStorageBytes < segmentFrameHeaderBytes+2 ||
		limits.MaxSegments < 1 || limits.MaxSegments > 4096 {
		return nil, fmt.Errorf("invalid block store limits")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create block store: %w", err)
	}
	store := &BlockStore{dir: dir, codec: codec, limits: limits}
	directory, err := os.Open(dir)
	if err != nil {
		return nil, fmt.Errorf("open block store directory: %w", err)
	}
	for {
		entries, readErr := directory.ReadDir(128)
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), "block-segment-") {
				continue
			}
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || len(store.paths) == limits.MaxSegments {
				directory.Close()
				return nil, fmt.Errorf("invalid or excessive block store segments")
			}
			store.paths = append(store.paths, filepath.Join(dir, entry.Name()))
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			directory.Close()
			return nil, fmt.Errorf("read block store directory: %w", readErr)
		}
	}
	if err := directory.Close(); err != nil {
		return nil, fmt.Errorf("close block store directory: %w", err)
	}
	sort.Strings(store.paths)
	for i, path := range store.paths {
		if filepath.Base(path) != blockSegmentName(i+1) {
			return nil, fmt.Errorf("block store segment sequence is not contiguous")
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("stat block segment: %w", err)
		}
		if !info.Mode().IsRegular() || info.Size() > limits.MaxSegmentBytes ||
			info.Size() > limits.MaxStorageBytes-store.used {
			return nil, fmt.Errorf("block store segment exceeds configured limits")
		}
		store.used += info.Size()
		if err := store.scanSegment(path, nil, true); err != nil {
			return nil, fmt.Errorf("recover block segment %q: %w", filepath.Base(path), err)
		}
		if i == len(store.paths)-1 {
			store.fileSize = info.Size()
		}
	}
	if store.stats.PayloadBytes+store.stats.FrameBytes+store.stats.CodecIDBytes != store.used {
		return nil, fmt.Errorf("block store byte accounting mismatch")
	}
	return store, nil
}

func blockSegmentName(index int) string {
	return fmt.Sprintf("block-segment-%08d.ctj", index)
}

// AppendBlock writes a frame but does not claim durability until Sync succeeds.
func (s *BlockStore) AppendBlock(metadata Metadata, records []Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.failed {
		return fmt.Errorf("block store is closed or requires recovery after a write failure")
	}
	if len(records) > s.limits.MaxBlockRecords {
		return fmt.Errorf("block exceeds configured record limit")
	}
	payload, err := s.codec.EncodeBlock(metadata, records)
	if err != nil {
		return fmt.Errorf("encode block: %w", err)
	}
	if len(payload) > s.limits.MaxBlockBytes || len(payload)+1+len(s.codec.Name()) > MaxPayloadBytes {
		return fmt.Errorf("block exceeds configured byte limit")
	}
	envelope := make([]byte, 1+len(s.codec.Name())+len(payload))
	envelope[0] = byte(len(s.codec.Name()))
	copy(envelope[1:], s.codec.Name())
	copy(envelope[1+len(s.codec.Name()):], payload)
	frameBytes := int64(segmentFrameHeaderBytes + len(envelope))
	if frameBytes > s.limits.MaxSegmentBytes || frameBytes > s.limits.MaxStorageBytes-s.used {
		return fmt.Errorf("block store capacity exceeded")
	}
	rotate := len(s.paths) == 0 || frameBytes > s.limits.MaxSegmentBytes-s.fileSize
	if rotate && len(s.paths) >= s.limits.MaxSegments {
		return fmt.Errorf("block store segment count limit exceeded")
	}
	if rotate {
		if s.file != nil {
			if err := s.syncAndClose(); err != nil {
				s.failed = true
				return err
			}
		}
		path := filepath.Join(s.dir, blockSegmentName(len(s.paths)+1))
		s.file, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			s.failed = true
			return fmt.Errorf("create block segment: %w", err)
		}
		s.paths = append(s.paths, path)
		s.fileSize = 0
	} else if s.file == nil {
		s.file, err = os.OpenFile(s.paths[len(s.paths)-1], os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			s.failed = true
			return fmt.Errorf("open block segment for append: %w", err)
		}
	}
	if err := writeSegmentFrame(s.file, envelope); err != nil {
		s.failed = true
		return fmt.Errorf("write block frame: %w", err)
	}
	s.fileSize += frameBytes
	s.used += frameBytes
	s.stats.Blocks++
	s.stats.Observations += uint64(len(records))
	s.stats.PayloadBytes += int64(len(payload))
	s.stats.FrameBytes += segmentFrameHeaderBytes
	s.stats.CodecIDBytes += int64(1 + len(s.codec.Name()))
	return nil
}

func (s *BlockStore) Stats() BlockStoreStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := s.stats
	stats.Segments = len(s.paths)
	stats.StoredBytes = s.used
	return stats
}

func (s *BlockStore) Sync() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.failed {
		return fmt.Errorf("block store is closed or requires recovery")
	}
	if s.file != nil {
		if err := s.file.Sync(); err != nil {
			s.failed = true
			return fmt.Errorf("sync block segment: %w", err)
		}
	}
	return nil
}

// Scan visits one decoded block at a time; the visitor must not call store methods.
func (s *BlockStore) Scan(visit func(Block) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.failed {
		return fmt.Errorf("block store is closed or requires recovery")
	}
	if visit == nil {
		return fmt.Errorf("block store visitor is required")
	}
	for _, path := range s.paths {
		if err := s.scanSegment(path, visit, false); err != nil {
			return fmt.Errorf("scan block segment %q: %w", filepath.Base(path), err)
		}
	}
	return nil
}

func (s *BlockStore) scanSegment(path string, visit func(Block) error, track bool) (result error) {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() {
		if err := file.Close(); err != nil && result == nil {
			result = fmt.Errorf("close scanned block segment: %w", err)
		}
	}()
	for {
		envelope, err := readSegmentFrame(file)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if len(envelope) < 2 || int(envelope[0])+1 >= len(envelope) {
			return fmt.Errorf("invalid block codec envelope")
		}
		nameLength := int(envelope[0])
		if string(envelope[1:1+nameLength]) != s.codec.Name() {
			return fmt.Errorf("block codec does not match configured codec")
		}
		payload := envelope[1+nameLength:]
		if len(payload) > s.limits.MaxBlockBytes {
			return fmt.Errorf("stored block exceeds configured byte limit")
		}
		block, err := s.codec.DecodeBlock(payload)
		if err != nil {
			return fmt.Errorf("decode stored block: %w", err)
		}
		if len(block.Records) > s.limits.MaxBlockRecords {
			return fmt.Errorf("stored block exceeds configured record limit")
		}
		if track {
			s.stats.Blocks++
			s.stats.Observations += uint64(len(block.Records))
			s.stats.PayloadBytes += int64(len(payload))
			s.stats.FrameBytes += segmentFrameHeaderBytes
			s.stats.CodecIDBytes += int64(1 + nameLength)
		}
		if visit != nil {
			if err := visit(block); err != nil {
				return err
			}
		}
	}
}

func (s *BlockStore) syncAndClose() error {
	syncErr := s.file.Sync()
	closeErr := s.file.Close()
	s.file = nil
	if syncErr != nil {
		syncErr = fmt.Errorf("sync block segment: %w", syncErr)
	}
	if closeErr != nil {
		closeErr = fmt.Errorf("close block segment: %w", closeErr)
	}
	return errors.Join(syncErr, closeErr)
}

func (s *BlockStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return fmt.Errorf("block store is already closed")
	}
	s.closed = true
	if s.file == nil {
		return nil
	}
	if s.failed {
		return s.file.Close()
	}
	return s.syncAndClose()
}
