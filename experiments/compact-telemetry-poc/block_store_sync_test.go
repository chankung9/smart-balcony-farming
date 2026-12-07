package telemetry

import (
	"context"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestBlockStoreCrossCodecHTTPRetryAndRegrouping(t *testing.T) {
	records, _ := v2CompatibilityFixture(t)
	config := BlockStoreLimits{
		MaxBlockRecords: 60, MaxBlockBytes: 64 << 10,
		MaxSegmentBytes: 128 << 10, MaxStorageBytes: 256 << 10, MaxSegments: 2,
	}
	dir := t.TempDir()
	codec := PackedColumnarCodec{Delta: true}
	store, err := OpenBlockStore(dir, codec, config)
	if err != nil {
		t.Fatal(err)
	}
	for _, block := range [][]Record{records[:60], records[60:]} {
		if err := store.AppendBlock(metadataFor("synthetic-v2-device", block[0].Observation), block); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = OpenBlockStore(dir, codec, config)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	}()

	receiver := NewReceiver(MaxPayloadBytes)
	receiver.MaxAcceptedPerRequest = 7
	server := httptest.NewServer(receiver)
	defer server.Close()
	client := SyncClient{HTTPClient: server.Client()}
	send := func(format, batch string, metadata Metadata, block []Record) SyncAcknowledgement {
		t.Helper()
		contentType, payload, err := EncodeSyncPayload(format, metadata, block)
		if err != nil {
			t.Fatal(err)
		}
		ack, _, err := client.Send(context.Background(), server.URL+"/v1/telemetry", SyncRequest{
			Format: format, ContentType: contentType, DeviceID: metadata.DeviceID,
			BatchID: batch, Payload: payload,
		})
		if err != nil {
			t.Fatal(err)
		}
		return ack
	}
	first := 0
	err = store.Scan(func(stored Block) error {
		block := stored.Records
		metadata := stored.Metadata
		if first == 0 {
			ack := send("jsonl", "partial", metadata, block[:20])
			if len(ack.AcceptedSequences) != 7 || len(ack.RejectedSequences) != 13 {
				t.Fatalf("unexpected partial acknowledgement: %+v", ack)
			}
			ack = send("jsonl", "partial", metadata, block[:20])
			if len(ack.AcceptedSequences) != 7 || receiver.AcceptedCount() != 7 {
				t.Fatalf("retry was not idempotent: %+v", ack)
			}
			receiver.MaxAcceptedPerRequest = 0
			ack = send("protobuf-block", "regrouped", metadata, block[:20])
			if len(ack.AcceptedSequences) != 20 || receiver.AcceptedCount() != 20 {
				t.Fatalf("re-encoded retry was not idempotent: %+v", ack)
			}
			ack = send("cbor-block", "remainder", metadata, block[20:])
			if len(ack.AcceptedSequences) != 40 {
				t.Fatalf("remainder was not acknowledged: %+v", ack)
			}
		} else {
			ack := send("jsonl", "second-block", metadata, block)
			if len(ack.AcceptedSequences) != 60 {
				t.Fatalf("second block was not acknowledged: %+v", ack)
			}
		}
		first++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if first != 2 || receiver.AcceptedCount() != uint64(len(records)) {
		t.Fatalf("recovered blocks=%d, distinct accepted=%d", first, receiver.AcceptedCount())
	}
	conflict := records[0]
	changed := *conflict.Observation.Value + 1
	conflict.Observation.Value = &changed
	ack := send("protobuf-block", "conflict", metadataFor("synthetic-v2-device", conflict.Observation), []Record{conflict})
	if len(ack.RejectedSequences) != 1 || receiver.AcceptedCount() != uint64(len(records)) {
		t.Fatalf("identity conflict was not rejected: %+v", ack)
	}
	offset := 0
	err = store.Scan(func(block Block) error {
		end := offset + len(block.Records)
		if end > len(records) || !reflect.DeepEqual(block.Records, records[offset:end]) {
			t.Fatal("HTTP requests changed retained records")
		}
		offset = end
		return nil
	})
	if err != nil || offset != len(records) {
		t.Fatalf("retained records=%d, scan error=%v", offset, err)
	}
}
