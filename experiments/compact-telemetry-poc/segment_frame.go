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

func writeSegmentFrame(w io.Writer, payload []byte) error {
	if len(payload) == 0 || len(payload) > MaxPayloadBytes {
		return fmt.Errorf("segment frame payload length outside supported bounds")
	}
	header := [segmentFrameHeaderBytes]byte{'C', 'T', 'J', '2'}
	binary.LittleEndian.PutUint32(header[4:8], uint32(len(payload)))
	binary.LittleEndian.PutUint32(header[8:12], crc32.ChecksumIEEE(payload))
	for _, part := range [][]byte{header[:], payload} {
		n, err := w.Write(part)
		if err != nil {
			return fmt.Errorf("write segment frame: %w", err)
		}
		if n != len(part) {
			return fmt.Errorf("write segment frame: %w", io.ErrShortWrite)
		}
	}
	return nil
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
