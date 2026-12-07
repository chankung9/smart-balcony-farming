package telemetry

import (
	"fmt"

	"github.com/fxamacker/cbor/v2"
)

type CBORCodec struct{}

var canonicalCBOR, cborModeErr = cbor.CanonicalEncOptions().EncMode()
var strictCBOR, cborDecModeErr = cbor.DecOptions{
	ExtraReturnErrors: cbor.ExtraDecErrorUnknownField,
	DupMapKey:         cbor.DupMapKeyEnforcedAPF,
	IndefLength:       cbor.IndefLengthForbidden,
	MaxArrayElements:  MaxBlockRecords,
	MaxMapPairs:       64,
	MaxNestedLevels:   16,
}.DecMode()

func (CBORCodec) Name() string { return "cbor" }

func (CBORCodec) EncodeRecord(record Record) ([]byte, error) {
	if err := record.Validate(); err != nil {
		return nil, err
	}
	if cborModeErr != nil {
		return nil, cborModeErr
	}
	raw, err := canonicalCBOR.Marshal(record)
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxPayloadBytes {
		return nil, fmt.Errorf("CBOR record exceeds maximum payload")
	}
	return raw, nil
}

func (CBORCodec) DecodeRecord(data []byte) (Record, error) {
	var record Record
	if cborDecModeErr != nil {
		return record, cborDecModeErr
	}
	if err := strictCBOR.Unmarshal(data, &record); err != nil {
		return Record{}, fmt.Errorf("decode CBOR record: %w", err)
	}
	if err := record.Validate(); err != nil {
		return Record{}, err
	}
	return record, nil
}

func (CBORCodec) EncodeBlock(metadata Metadata, records []Record) ([]byte, error) {
	if err := validateBlock(metadata, records); err != nil {
		return nil, err
	}
	if cborModeErr != nil {
		return nil, cborModeErr
	}
	raw, err := canonicalCBOR.Marshal(toBlockWire(metadata, records))
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxPayloadBytes {
		return nil, fmt.Errorf("CBOR block exceeds maximum payload")
	}
	return raw, nil
}

func (CBORCodec) DecodeBlock(data []byte) (Block, error) {
	var wire blockWire
	if cborDecModeErr != nil {
		return Block{}, cborDecModeErr
	}
	if len(data) > MaxPayloadBytes {
		return Block{}, fmt.Errorf("CBOR block exceeds maximum payload")
	}
	if err := strictCBOR.Unmarshal(data, &wire); err != nil {
		return Block{}, fmt.Errorf("decode CBOR block: %w", err)
	}
	if wire.FormatVersion != FormatVersion || wire.SchemaVersion != SchemaVersion {
		return Block{}, fmt.Errorf("unsupported CBOR format/schema version %d/%d", wire.FormatVersion, wire.SchemaVersion)
	}
	block, err := fromBlockWire(wire)
	if err != nil {
		return Block{}, err
	}
	return block, nil
}
