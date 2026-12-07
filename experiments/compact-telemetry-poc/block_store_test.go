package telemetry

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBlockStoreWritesMultipleBlocksAndRecovers(t *testing.T) {
	records, metadata := testDataset(t, 6)
	codec := PackedColumnarCodec{Delta: true}
	firstPayload, err := codec.EncodeBlock(metadata, records[:10])
	if err != nil {
		t.Fatal(err)
	}
	frameSize := int64(segmentFrameHeaderBytes + 1 + len(codec.Name()) + len(firstPayload))
	limits := BlockStoreLimits{MaxBlockRecords: 10, MaxBlockBytes: MaxPayloadBytes,
		MaxSegmentBytes: frameSize * 2, MaxSegments: 4, MaxStorageBytes: 1 << 20}
	dir := t.TempDir()
	store, err := OpenBlockStore(dir, codec, limits)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(records); i += 10 {
		if err := store.AppendBlock(metadata, records[i:i+10]); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Sync(); err != nil {
		t.Fatal(err)
	}
	writtenStats := store.Stats()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	recovered, err := OpenBlockStore(dir, codec, limits)
	if err != nil {
		t.Fatal(err)
	}
	var actual []Record
	if err := recovered.Scan(func(block Block) error {
		actual = append(actual, block.Records...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actual, records) {
		t.Fatal("restart changed stored observations or identities")
	}
	if got := recovered.Stats(); got != writtenStats || got.Observations != uint64(len(records)) ||
		got.StoredBytes != got.PayloadBytes+got.FrameBytes+got.CodecIDBytes {
		t.Fatalf("recovered byte or record accounting differs: %+v vs %+v", got, writtenStats)
	}
	if len(recovered.paths) < 2 || len(recovered.paths) >= len(records)/10 {
		t.Fatalf("expected rotation with multiple blocks per segment; got %d segments", len(recovered.paths))
	}
	if err := recovered.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenBlockStore(dir, ColumnarCodec{}, limits); err == nil || !strings.Contains(err.Error(), "codec") {
		t.Fatalf("wrong storage codec was not explicitly rejected: %v", err)
	}
}

func TestBlockStoreCapacityAndIncompleteTail(t *testing.T) {
	records, metadata := testDataset(t, 2)
	codec := ColumnarCodec{}
	payload, err := codec.EncodeBlock(metadata, records[:5])
	if err != nil {
		t.Fatal(err)
	}
	frameSize := int64(segmentFrameHeaderBytes + 1 + len(codec.Name()) + len(payload))
	limits := BlockStoreLimits{MaxBlockRecords: 5, MaxBlockBytes: MaxPayloadBytes,
		MaxSegmentBytes: frameSize * 2, MaxSegments: 2, MaxStorageBytes: frameSize}
	dir := t.TempDir()
	store, err := OpenBlockStore(dir, codec, limits)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AppendBlock(metadata, records[:5]); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendBlock(metadata, records[5:]); err == nil || !strings.Contains(err.Error(), "capacity") {
		t.Fatalf("capacity was not explicitly enforced: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, blockSegmentName(1))
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("CTJ")); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	limits.MaxStorageBytes += 3
	if _, err := OpenBlockStore(dir, codec, limits); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("incomplete tail was not explicitly reported: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() != frameSize+3 {
		t.Fatalf("failed recovery changed the original segment: %v", err)
	}
}
