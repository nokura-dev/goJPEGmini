package metadata

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func buildMinimalJPEGWithEXIF(orientation uint16, withGPS bool) []byte {
	var tiff bytes.Buffer
	// Big-endian TIFF header
	tiff.Write([]byte{'M', 'M'})
	_ = binary.Write(&tiff, binary.BigEndian, uint16(0x002A))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(8)) // IFD0 offset

	entries := 2
	if withGPS {
		entries = 3
	}
	_ = binary.Write(&tiff, binary.BigEndian, uint16(entries))
	// Entry 1: Orientation (0x0112), SHORT (3), count=1
	_ = binary.Write(&tiff, binary.BigEndian, uint16(0x0112))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(3))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(1))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(orientation))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(0))
	// Entry 2: ImageWidth (0x0100), LONG (4), count=1
	_ = binary.Write(&tiff, binary.BigEndian, uint16(0x0100))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(4))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(1))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(4000))
	if withGPS {
		// Entry 3: GPSInfo IFD pointer (0x8825)
		gpsOffset := uint32(8 + 2 + entries*12 + 4)
		_ = binary.Write(&tiff, binary.BigEndian, uint16(0x8825))
		_ = binary.Write(&tiff, binary.BigEndian, uint16(4))
		_ = binary.Write(&tiff, binary.BigEndian, uint32(1))
		_ = binary.Write(&tiff, binary.BigEndian, gpsOffset)
	}
	// Next IFD pointer
	_ = binary.Write(&tiff, binary.BigEndian, uint32(0))
	if withGPS {
		// Minimal GPS IFD with 1 entry (GPSVersionID)
		_ = binary.Write(&tiff, binary.BigEndian, uint16(1))
		_ = binary.Write(&tiff, binary.BigEndian, uint16(0x0000))
		_ = binary.Write(&tiff, binary.BigEndian, uint16(1))
		_ = binary.Write(&tiff, binary.BigEndian, uint32(4))
		tiff.Write([]byte{2, 3, 0, 0})
		_ = binary.Write(&tiff, binary.BigEndian, uint32(0))
	}

	exifPayload := append(append([]byte{}, exifPrefix...), tiff.Bytes()...)

	var jpg bytes.Buffer
	jpg.Write([]byte{0xFF, 0xD8}) // SOI
	writeSegments(&jpg, []Segment{{Marker: markerAPP1, Payload: exifPayload}})
	jpg.Write([]byte{0xFF, 0xDA, 0x00, 0x02, 0xFF, 0xD9}) // SOS + EOI
	return jpg.Bytes()
}

func TestExtractAndApplyMetadataModes(t *testing.T) {
	src := buildMinimalJPEGWithEXIF(6, true)
	bundle, err := ExtractBytes(src)
	if err != nil {
		t.Fatalf("ExtractBytes failed: %v", err)
	}
	if bundle.Orientation != 6 {
		t.Fatalf("got orientation %d, want 6", bundle.Orientation)
	}

	dst := []byte{0xFF, 0xD8, 0xFF, 0xDA, 0x00, 0x02, 0xFF, 0xD9}

	// ModeKeep preserves EXIF, normalizes Orientation to 1, keeps GPS pointer.
	kept, warnings, err := ApplyBytes(dst, bundle, ModeKeep, 1600, 1067)
	if err != nil {
		t.Fatalf("ApplyBytes keep failed: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	keptBundle, err := ExtractBytes(kept)
	if err != nil {
		t.Fatalf("re-extract keep failed: %v", err)
	}
	if keptBundle.Orientation != 1 {
		t.Fatalf("expected normalized orientation 1, got %d", keptBundle.Orientation)
	}
	if !hasGPSBytes(keptBundle.EXIF[len(exifPrefix):]) {
		t.Fatal("expected GPS pointer preserved in keep mode")
	}

	// ModeRemoveGPS removes GPS pointer and warns zero residual GPS.
	noGPS, warnings, err := ApplyBytes(dst, bundle, ModeRemoveGPS, 1600, 1067)
	if err != nil {
		t.Fatalf("ApplyBytes remove_gps failed: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	noGPSBundle, err := ExtractBytes(noGPS)
	if err != nil {
		t.Fatalf("re-extract remove_gps failed: %v", err)
	}
	if hasGPSBytes(noGPSBundle.EXIF[len(exifPrefix):]) {
		t.Fatal("GPS pointer was NOT removed in remove_gps mode")
	}

	// ModeStrip removes EXIF completely.
	stripped, _, err := ApplyBytes(dst, bundle, ModeStrip, 1600, 1067)
	if err != nil {
		t.Fatalf("ApplyBytes strip failed: %v", err)
	}
	strippedBundle, err := ExtractBytes(stripped)
	if err != nil {
		t.Fatalf("re-extract strip failed: %v", err)
	}
	if len(strippedBundle.EXIF) != 0 {
		t.Fatal("expected EXIF removed in strip mode")
	}
}
