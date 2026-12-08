package telemetry

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
)

const segmentFrameHeaderBytes = 12

var errIncompleteSegmentFrame = errors.New("incomplete segment frame")

type segmentFrameFault struct {
	reason        string
	frameBytes    int64
	boundaryKnown bool
	cause         error
}

func (f segmentFrameFault) Error() string {
	return f.reason
}

func (f segmentFrameFault) Unwrap() error {
	return f.cause
}

func writeSegmentFrame(w io.Writer, payload []byte) error {
	_, _, err := writeSegmentFrameCount(w, payload)
	return err
}

func writeSegmentFrameCount(w io.Writer, payload []byte) (int64, uint64, error) {
	return writeSegmentFrameCountAfterHeader(w, payload, nil)
}

func writeSegmentFrameCountAfterHeader(
	w io.Writer, payload []byte, afterHeader func() error,
) (int64, uint64, error) {
	if len(payload) == 0 || len(payload) > MaxPayloadBytes {
		return 0, 0, fmt.Errorf("segment frame payload length outside supported bounds")
	}
	header := [segmentFrameHeaderBytes]byte{'C', 'T', 'J', '2'}
	binary.LittleEndian.PutUint32(header[4:8], uint32(len(payload)))
	binary.LittleEndian.PutUint32(header[8:12], crc32.ChecksumIEEE(payload))
	var bytesWritten int64
	var writeOps uint64
	for partIndex, part := range [][]byte{header[:], payload} {
		n, err := w.Write(part)
		writeOps++
		bytesWritten += int64(n)
		if err != nil {
			return bytesWritten, writeOps, fmt.Errorf("write segment frame: %w", err)
		}
		if n != len(part) {
			return bytesWritten, writeOps, fmt.Errorf("write segment frame: %w", io.ErrShortWrite)
		}
		if partIndex == 0 && afterHeader != nil {
			if err := afterHeader(); err != nil {
				return bytesWritten, writeOps, fmt.Errorf("write segment frame payload: %w", err)
			}
		}
	}
	return bytesWritten, writeOps, nil
}

func readSegmentFrameForRecovery(r io.Reader) ([]byte, int64, error) {
	var header [segmentFrameHeaderBytes]byte
	n, err := io.ReadFull(r, header[:])
	if err != nil {
		if err == io.EOF && n == 0 {
			return nil, 0, io.EOF
		}
		return nil, 0, segmentFrameFault{
			reason: fmt.Sprintf("%v: incomplete header: %v", errIncompleteSegmentFrame, err), cause: errIncompleteSegmentFrame,
		}
	}
	if string(header[:4]) != "CTJ2" {
		return nil, 0, segmentFrameFault{reason: "invalid segment frame magic"}
	}
	length := binary.LittleEndian.Uint32(header[4:8])
	if length == 0 || length > MaxPayloadBytes {
		return nil, 0, segmentFrameFault{
			reason: fmt.Sprintf("invalid segment frame payload length %d", length),
		}
	}
	payload := make([]byte, int(length))
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, 0, segmentFrameFault{
			reason: fmt.Sprintf("%v: incomplete payload: %v", errIncompleteSegmentFrame, err), cause: errIncompleteSegmentFrame,
		}
	}
	frameBytes := int64(segmentFrameHeaderBytes) + int64(length)
	if crc32.ChecksumIEEE(payload) != binary.LittleEndian.Uint32(header[8:12]) {
		return nil, frameBytes, segmentFrameFault{
			reason: "segment frame checksum mismatch", frameBytes: frameBytes, boundaryKnown: true,
		}
	}
	return payload, frameBytes, nil
}

func readSegmentFrame(r io.Reader) ([]byte, error) {
	var header [segmentFrameHeaderBytes]byte
	n, err := io.ReadFull(r, header[:])
	if err != nil {
		if err == io.EOF && n == 0 {
			return nil, io.EOF
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil, fmt.Errorf("%w: header: %v", errIncompleteSegmentFrame, err)
		}
		return nil, fmt.Errorf("read segment frame header: %w", err)
	}
	if string(header[:4]) != "CTJ2" {
		return nil, fmt.Errorf("invalid segment frame magic")
	}
	length := binary.LittleEndian.Uint32(header[4:8])
	if length == 0 || length > MaxPayloadBytes {
		return nil, fmt.Errorf("invalid segment frame payload length %d", length)
	}
	payload := make([]byte, int(length))
	if _, err := io.ReadFull(r, payload); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil, fmt.Errorf("%w: payload: %v", errIncompleteSegmentFrame, err)
		}
		return nil, fmt.Errorf("read segment frame payload: %w", err)
	}
	if crc32.ChecksumIEEE(payload) != binary.LittleEndian.Uint32(header[8:12]) {
		return nil, fmt.Errorf("segment frame checksum mismatch")
	}
	return payload, nil
}
