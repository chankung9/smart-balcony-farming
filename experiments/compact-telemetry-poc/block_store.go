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
	Segments      int
	Blocks        uint64
	Observations  uint64
	PayloadBytes  int64
	FrameBytes    int64
	CodecIDBytes  int64
	UnparsedBytes int64
	StoredBytes   int64
}

type BlockStoreWriteStats struct {
	WriteOps            uint64
	BytesWritten        int64
	SyncOps             uint64
	PayloadBytesWritten int64
	FrameBytesWritten   int64
	CodecIDBytesWritten int64
}

type SegmentFault struct {
	Segment       string
	Offset        int64
	Reason        string
	FrameBytes    int64
	BoundaryKnown bool
	Truncated     bool
}

type SegmentFaultHandler func(SegmentFault) error

// BlockStore is an append-only prototype; it does not implement retention or acknowledgements.
type BlockStore struct {
	mu                  sync.Mutex
	dir                 string
	codec               Codec
	limits              BlockStoreLimits
	paths               []string
	used                int64
	file                *os.File
	fileSize            int64
	nextSegment         int
	dirSyncPending      bool
	stats               BlockStoreStats
	writeOps            uint64
	bytesWritten        int64
	syncOps             uint64
	payloadBytesWritten int64
	frameBytesWritten   int64
	codecIDBytesWritten int64
	failed              bool
	closed              bool
	faultHook           func(string) error
}

func OpenBlockStore(dir string, codec Codec, limits BlockStoreLimits) (*BlockStore, error) {
	return openBlockStore(dir, codec, limits, false, nil)
}

func OpenBlockStoreRecover(dir string, codec Codec, limits BlockStoreLimits, handler SegmentFaultHandler) (*BlockStore, error) {
	return openBlockStore(dir, codec, limits, true, handler)
}

func openBlockStore(dir string, codec Codec, limits BlockStoreLimits, recover bool, handler SegmentFaultHandler) (*BlockStore, error) {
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
	store := &BlockStore{dir: dir, codec: codec, limits: limits, nextSegment: 1}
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
			segmentIndex, err := parseBlockSegmentIndex(entry.Name())
			if err != nil {
				directory.Close()
				return nil, err
			}
			store.paths = append(store.paths, filepath.Join(dir, entry.Name()))
			if segmentIndex >= store.nextSegment {
				store.nextSegment = segmentIndex + 1
			}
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
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("stat block segment: %w", err)
		}
		if !info.Mode().IsRegular() || info.Size() > limits.MaxSegmentBytes ||
			info.Size() > limits.MaxStorageBytes-store.used {
			return nil, fmt.Errorf("block store segment exceeds configured limits")
		}
		if err := store.scanSegmentMode(path, nil, true, recover, handler); err != nil {
			return nil, fmt.Errorf("recover block segment %q: %w", filepath.Base(path), err)
		}
		info, err = os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("stat recovered block segment: %w", err)
		}
		store.used += info.Size()
		if i == len(store.paths)-1 {
			store.fileSize = info.Size()
		}
	}
	store.stats.Segments = len(store.paths)
	store.stats.StoredBytes = store.used
	if store.stats.PayloadBytes+store.stats.FrameBytes+store.stats.CodecIDBytes+store.stats.UnparsedBytes != store.used {
		return nil, fmt.Errorf("block store byte accounting mismatch")
	}
	return store, nil
}

func blockSegmentName(index int) string {
	return fmt.Sprintf("block-segment-%08d.ctj", index)
}

func parseBlockSegmentIndex(name string) (int, error) {
	var index int
	if _, err := fmt.Sscanf(name, "block-segment-%08d.ctj", &index); err != nil ||
		index < 1 || name != blockSegmentName(index) {
		return 0, fmt.Errorf("invalid block store segment name %q", name)
	}
	return index, nil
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
		if s.nextSegment < 1 {
			s.failed = true
			return fmt.Errorf("block store segment identifier exhausted")
		}
		path := filepath.Join(s.dir, blockSegmentName(s.nextSegment))
		if err := s.injectFault("before-segment-create"); err != nil {
			s.failed = true
			return fmt.Errorf("create block segment: %w", err)
		}
		s.file, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			s.failed = true
			return fmt.Errorf("create block segment: %w", err)
		}
		s.paths = append(s.paths, path)
		sort.Strings(s.paths)
		s.nextSegment++
		s.fileSize = 0
		s.dirSyncPending = true
	} else if s.file == nil {
		s.file, err = os.OpenFile(s.paths[len(s.paths)-1], os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			s.failed = true
			return fmt.Errorf("open block segment for append: %w", err)
		}
	}
	writtenBytes, writeOps, err := writeSegmentFrameCountAfterHeader(
		s.file, envelope, func() error { return s.injectFault("after-block-frame-header") },
	)
	s.bytesWritten += writtenBytes
	s.writeOps += writeOps
	if err != nil {
		s.failed = true
		return fmt.Errorf("write block frame: %w", err)
	}
	s.fileSize += frameBytes
	s.used += frameBytes
	s.payloadBytesWritten += int64(len(payload))
	s.frameBytesWritten += segmentFrameHeaderBytes
	s.codecIDBytesWritten += int64(1 + len(s.codec.Name()))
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

func (s *BlockStore) ApplicationWriteStats() BlockStoreWriteStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := BlockStoreWriteStats{
		WriteOps: s.writeOps, BytesWritten: s.bytesWritten, SyncOps: s.syncOps,
		PayloadBytesWritten: s.payloadBytesWritten, FrameBytesWritten: s.frameBytesWritten,
		CodecIDBytesWritten: s.codecIDBytesWritten,
	}
	return stats
}

func (s *BlockStore) Sync() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.failed {
		return fmt.Errorf("block store is closed or requires recovery")
	}
	if s.file != nil {
		s.syncOps++
		if err := s.injectFault("before-block-sync"); err != nil {
			s.failed = true
			return fmt.Errorf("sync block segment: %w", err)
		}
		if err := s.file.Sync(); err != nil {
			s.failed = true
			return fmt.Errorf("sync block segment: %w", err)
		}
	}
	if s.dirSyncPending {
		if err := s.injectFault("before-segment-directory-sync"); err != nil {
			s.failed = true
			return fmt.Errorf("synchronize block segment directory entry: %w", err)
		}
		if err := syncDirectory(s.dir); err != nil {
			s.failed = true
			return fmt.Errorf("synchronize block segment directory entry: %w", err)
		}
		s.dirSyncPending = false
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

func (s *BlockStore) ScanRecover(visit func(Block) error, handler SegmentFaultHandler) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.failed {
		return fmt.Errorf("block store is closed or requires recovery")
	}
	if visit == nil {
		return fmt.Errorf("block store visitor is required")
	}
	for _, path := range s.paths {
		if err := s.scanSegmentMode(path, visit, false, true, handler); err != nil {
			return fmt.Errorf("scan block segment %q: %w", filepath.Base(path), err)
		}
	}
	return nil
}

func (s *BlockStore) SegmentPaths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.paths...)
}

func (s *BlockStore) SegmentRecords(path string) ([]Record, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.failed {
		return nil, 0, fmt.Errorf("block store is closed or requires recovery")
	}
	if !s.containsPath(path) {
		return nil, 0, fmt.Errorf("segment does not belong to block store")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, 0, err
	}
	var records []Record
	err = s.scanSegmentMode(path, func(block Block) error {
		records = append(records, block.Records...)
		return nil
	}, false, true, nil)
	return records, info.Size(), err
}

func (s *BlockStore) NeedsRotation(frameBytes int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.failed {
		return false, fmt.Errorf("block store is closed or requires recovery")
	}
	if frameBytes < 1 || frameBytes > s.limits.MaxSegmentBytes {
		return false, fmt.Errorf("block frame exceeds segment limit")
	}
	return len(s.paths) == 0 || frameBytes > s.limits.MaxSegmentBytes-s.fileSize, nil
}

func (s *BlockStore) RemoveSegment(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.failed {
		return fmt.Errorf("block store is closed or requires recovery")
	}
	if !s.containsPath(path) {
		return fmt.Errorf("segment does not belong to block store")
	}
	if s.file != nil && filepath.Clean(path) == filepath.Clean(s.paths[len(s.paths)-1]) {
		if err := s.syncAndClose(); err != nil {
			s.failed = true
			return err
		}
	}
	if err := s.injectFault("before-segment-remove"); err != nil {
		s.failed = true
		return fmt.Errorf("remove block segment: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat segment before removal: %w", err)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove block segment: %w", err)
	}
	remaining := s.paths[:0]
	for _, existing := range s.paths {
		if filepath.Clean(existing) != filepath.Clean(path) {
			remaining = append(remaining, existing)
		}
	}
	s.paths = remaining
	s.used -= info.Size()
	s.fileSize = 0
	if len(s.paths) > 0 {
		lastInfo, err := os.Stat(s.paths[len(s.paths)-1])
		if err != nil {
			s.failed = true
			return fmt.Errorf("stat latest segment after removal: %w", err)
		}
		s.fileSize = lastInfo.Size()
	}
	s.stats = BlockStoreStats{}
	for _, segment := range s.paths {
		if err := s.scanSegmentMode(segment, nil, true, true, nil); err != nil {
			s.failed = true
			return fmt.Errorf("recount segment after removal: %w", err)
		}
	}
	s.stats.Segments = len(s.paths)
	s.stats.StoredBytes = s.used
	if s.stats.PayloadBytes+s.stats.FrameBytes+s.stats.CodecIDBytes+s.stats.UnparsedBytes != s.used {
		s.failed = true
		return fmt.Errorf("block store byte accounting mismatch after removal")
	}
	if err := s.injectFault("after-segment-remove-before-directory-sync"); err != nil {
		s.failed = true
		return fmt.Errorf("synchronize block segment removal: %w", err)
	}
	return syncDirectory(filepath.Dir(path))
}

func (s *BlockStore) injectFault(point string) error {
	if s.faultHook != nil {
		return s.faultHook(point)
	}
	return nil
}

func (s *BlockStore) containsPath(path string) bool {
	for _, existing := range s.paths {
		if filepath.Clean(existing) == filepath.Clean(path) {
			return true
		}
	}
	return false
}

func (s *BlockStore) scanSegment(path string, visit func(Block) error, track bool) (result error) {
	return s.scanSegmentMode(path, visit, track, false, nil)
}

func (s *BlockStore) scanSegmentMode(path string, visit func(Block) error, track, recover bool, handler SegmentFaultHandler) (result error) {
	var file *os.File
	var err error
	if recover {
		file, err = os.OpenFile(path, os.O_RDWR, 0)
	} else {
		file, err = os.Open(path)
	}
	if err != nil {
		return err
	}
	defer func() {
		if err := file.Close(); err != nil && result == nil {
			result = fmt.Errorf("close scanned block segment: %w", err)
		}
	}()
	for {
		offset, err := file.Seek(0, io.SeekCurrent)
		if err != nil {
			return err
		}
		var envelope []byte
		var frameBytes int64
		if recover {
			envelope, frameBytes, err = readSegmentFrameForRecovery(file)
		} else {
			envelope, err = readSegmentFrame(file)
			if err == nil {
				frameBytes = int64(segmentFrameHeaderBytes + len(envelope))
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			var fault segmentFrameFault
			if recover && errors.As(err, &fault) {
				report := SegmentFault{
					Segment: filepath.Base(path), Offset: offset, Reason: fault.reason,
					FrameBytes: fault.frameBytes, BoundaryKnown: fault.boundaryKnown,
				}
				if handler != nil {
					if callbackErr := handler(report); callbackErr != nil {
						return fmt.Errorf("report segment recovery fault: %w", callbackErr)
					}
				}
				if fault.boundaryKnown {
					if track {
						s.stats.UnparsedBytes += fault.frameBytes
					}
					continue
				}
				if !recover {
					return err
				}
				if truncateErr := file.Truncate(offset); truncateErr != nil {
					return fmt.Errorf("truncate unrecoverable segment tail: %w", truncateErr)
				}
				if syncErr := file.Sync(); syncErr != nil {
					return fmt.Errorf("sync truncated segment tail: %w", syncErr)
				}
				return nil
			}
			return err
		}
		if len(envelope) < 2 || int(envelope[0])+1 >= len(envelope) {
			err = fmt.Errorf("invalid block codec envelope")
			if !recover {
				return err
			}
			if handler != nil {
				if callbackErr := handler(SegmentFault{
					Segment: filepath.Base(path), Offset: offset, Reason: err.Error(),
					FrameBytes: frameBytes, BoundaryKnown: true,
				}); callbackErr != nil {
					return fmt.Errorf("report invalid block envelope: %w", callbackErr)
				}
			}
			if track {
				s.stats.UnparsedBytes += frameBytes
			}
			continue
		}
		nameLength := int(envelope[0])
		if string(envelope[1:1+nameLength]) != s.codec.Name() {
			err = fmt.Errorf("block codec does not match configured codec")
			if !recover {
				return err
			}
			if handler != nil {
				if callbackErr := handler(SegmentFault{
					Segment: filepath.Base(path), Offset: offset, Reason: err.Error(),
					FrameBytes: frameBytes, BoundaryKnown: true,
				}); callbackErr != nil {
					return fmt.Errorf("report codec mismatch: %w", callbackErr)
				}
			}
			if track {
				s.stats.UnparsedBytes += frameBytes
			}
			continue
		}
		payload := envelope[1+nameLength:]
		if len(payload) > s.limits.MaxBlockBytes {
			err = fmt.Errorf("stored block exceeds configured byte limit")
			if !recover {
				return err
			}
			if handler != nil {
				if callbackErr := handler(SegmentFault{
					Segment: filepath.Base(path), Offset: offset, Reason: err.Error(),
					FrameBytes: frameBytes, BoundaryKnown: true,
				}); callbackErr != nil {
					return fmt.Errorf("report oversized block: %w", callbackErr)
				}
			}
			if track {
				s.stats.UnparsedBytes += frameBytes
			}
			continue
		}
		block, err := s.codec.DecodeBlock(payload)
		if err != nil {
			if recover {
				if handler != nil {
					if callbackErr := handler(SegmentFault{
						Segment: filepath.Base(path), Offset: offset, Reason: "decode stored block: " + err.Error(),
						FrameBytes: frameBytes, BoundaryKnown: true,
					}); callbackErr != nil {
						return fmt.Errorf("report undecodable stored block: %w", callbackErr)
					}
				}
				if track {
					s.stats.UnparsedBytes += frameBytes
				}
				continue
			}
			return fmt.Errorf("decode stored block: %w", err)
		}
		if len(block.Records) > s.limits.MaxBlockRecords {
			err = fmt.Errorf("stored block exceeds configured record limit")
			if !recover {
				return err
			}
			if handler != nil {
				if callbackErr := handler(SegmentFault{
					Segment: filepath.Base(path), Offset: offset, Reason: err.Error(),
					FrameBytes: frameBytes, BoundaryKnown: true,
				}); callbackErr != nil {
					return fmt.Errorf("report oversized record count: %w", callbackErr)
				}
			}
			if track {
				s.stats.UnparsedBytes += frameBytes
			}
			continue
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
	s.syncOps++
	syncErr := s.injectFault("before-block-sync")
	if syncErr == nil {
		syncErr = s.file.Sync()
	}
	if syncErr == nil && s.dirSyncPending {
		syncErr = s.injectFault("before-segment-directory-sync")
		if syncErr == nil {
			syncErr = syncDirectory(s.dir)
		}
		if syncErr == nil {
			s.dirSyncPending = false
		}
	}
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
