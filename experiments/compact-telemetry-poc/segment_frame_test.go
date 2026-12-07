package telemetry

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

func TestSegmentFramesRecoverAfterPayloadCorruption(t *testing.T) {
	var segment bytes.Buffer
	for _, payload := range [][]byte{[]byte("first"), []byte("second"), []byte("third")} {
		if err := writeSegmentFrame(&segment, payload); err != nil {
			t.Fatal(err)
		}
	}
	data := segment.Bytes()
	data[segmentFrameHeaderBytes+len("first")+segmentFrameHeaderBytes] ^= 0x80
	reader := bytes.NewReader(data)
	first, err := readSegmentFrame(reader)
	if err != nil || string(first) != "first" {
		t.Fatalf("first frame: %q, %v", first, err)
	}
	if _, err := readSegmentFrame(reader); err == nil {
		t.Fatal("corrupt payload was accepted")
	}
	third, err := readSegmentFrame(reader)
	if err != nil || string(third) != "third" {
		t.Fatalf("independent later frame: %q, %v", third, err)
	}
	if _, err := readSegmentFrame(reader); err != io.EOF {
		t.Fatalf("expected clean end of segment, got %v", err)
	}
}

func TestSegmentFrameRejectsTornAndOversizedData(t *testing.T) {
	var segment bytes.Buffer
	if err := writeSegmentFrame(&segment, []byte("payload")); err != nil {
		t.Fatal(err)
	}
	for _, length := range []int{1, segmentFrameHeaderBytes - 1, segmentFrameHeaderBytes + 1} {
		if _, err := readSegmentFrame(bytes.NewReader(segment.Bytes()[:length])); !errors.Is(err, errIncompleteSegmentFrame) {
			t.Fatalf("length %d: expected incomplete frame, got %v", length, err)
		}
	}
	oversized := append([]byte(nil), segment.Bytes()...)
	oversized[4], oversized[5], oversized[6], oversized[7] = 0xff, 0xff, 0xff, 0xff
	if _, err := readSegmentFrame(bytes.NewReader(oversized)); err == nil {
		t.Fatal("oversized frame was accepted")
	}
	if err := writeSegmentFrame(io.Discard, make([]byte, MaxPayloadBytes+1)); err == nil {
		t.Fatal("oversized payload was accepted")
	}
}
