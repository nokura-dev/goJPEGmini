package metadata

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// Mode controls how metadata segments are handled.
type Mode string

const (
	ModeKeep      Mode = "keep"
	ModeRemoveGPS Mode = "remove_gps"
	ModeStrip     Mode = "strip"
)

// JPEG markers.
const (
	markerSOI   byte = 0xD8
	markerEOI   byte = 0xD9
	markerSOS   byte = 0xDA
	markerAPP0  byte = 0xE0
	markerAPP1  byte = 0xE1
	markerAPP2  byte = 0xE2
	markerAPP13 byte = 0xED
)

var (
	exifPrefix = []byte("Exif\x00\x00")
	xmpPrefix  = []byte("http://ns.adobe.com/xap/1.0/\x00")
	iccPrefix  = []byte("ICC_PROFILE\x00")
)

// Segment holds one raw JPEG APP marker payload (excluding 0xFF, marker, and 2-byte length).
type Segment struct {
	Marker  byte
	Payload []byte
}

// Bundle holds extracted metadata from a source JPEG.
type Bundle struct {
	Orientation int
	EXIF        []byte    // APP1 Exif payload (with "Exif\x00\x00" header)
	XMP         []byte    // APP1 XMP payload (with Adobe XMP header)
	IPTC        []byte    // APP13 payload
	ICC         []Segment // APP2 ICC_PROFILE segments (in order)
}

// Extract reads metadata segments and EXIF Orientation from a JPEG file.
func Extract(path string) (*Bundle, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read JPEG for metadata: %w", err)
	}
	return ExtractBytes(data)
}

// ExtractBytes parses JPEG APP segments from raw bytes.
func ExtractBytes(data []byte) (*Bundle, error) {
	if len(data) < 2 || data[0] != 0xFF || data[1] != markerSOI {
		return nil, fmt.Errorf("not a valid JPEG (missing SOI)")
	}

	b := &Bundle{Orientation: 1}
	i := 2
	for i < len(data) {
		if data[i] != 0xFF {
			break
		}
		for i < len(data) && data[i] == 0xFF {
			i++
		}
		if i >= len(data) {
			break
		}
		m := data[i]
		i++
		if m == markerSOS || m == markerEOI {
			break
		}
		if m == 0x00 || (m >= 0xD0 && m <= 0xD7) || m == 0x01 {
			continue
		}
		if i+2 > len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[i : i+2]))
		if segLen < 2 || i+segLen > len(data) {
			break
		}
		payload := make([]byte, segLen-2)
		copy(payload, data[i+2:i+segLen])
		i += segLen

		switch m {
		case markerAPP1:
			if bytes.HasPrefix(payload, exifPrefix) {
				b.EXIF = payload
				if ori := readTIFFOrientation(payload[len(exifPrefix):]); ori >= 1 && ori <= 8 {
					b.Orientation = ori
				}
			} else if bytes.HasPrefix(payload, xmpPrefix) {
				b.XMP = payload
			}
		case markerAPP2:
			if bytes.HasPrefix(payload, iccPrefix) {
				b.ICC = append(b.ICC, Segment{Marker: m, Payload: payload})
			}
		case markerAPP13:
			b.IPTC = payload
		}
	}
	return b, nil
}

// Apply injects rebuilt metadata segments from srcBundle into a JPEG file according to mode.
// Output dimensions are updated inside EXIF tags where present.
func Apply(jpegPath string, bundle *Bundle, mode Mode, outW, outH int) ([]string, error) {
	if bundle == nil {
		return nil, nil
	}
	data, err := os.ReadFile(jpegPath)
	if err != nil {
		return nil, fmt.Errorf("read JPEG for metadata inject: %w", err)
	}
	out, warnings, err := ApplyBytes(data, bundle, mode, outW, outH)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(jpegPath, out, 0o644); err != nil {
		return nil, fmt.Errorf("write JPEG with metadata: %w", err)
	}
	return warnings, nil
}

// ApplyBytes replaces metadata APP segments in dstJPEG with rebuilt segments from bundle.
func ApplyBytes(dstJPEG []byte, bundle *Bundle, mode Mode, outW, outH int) ([]byte, []string, error) {
	if len(dstJPEG) < 2 || dstJPEG[0] != 0xFF || dstJPEG[1] != markerSOI {
		return nil, nil, fmt.Errorf("destination is not a valid JPEG (missing SOI)")
	}
	var warnings []string

	// Build replacement segments to insert right after SOI (+ optional APP0).
	var inject []Segment
	if mode == ModeKeep || mode == ModeRemoveGPS {
		if len(bundle.EXIF) > len(exifPrefix) {
			rebuilt, w := rewriteEXIF(bundle.EXIF, mode == ModeRemoveGPS, outW, outH)
			warnings = append(warnings, w...)
			if len(rebuilt) > len(exifPrefix) {
				inject = append(inject, Segment{Marker: markerAPP1, Payload: rebuilt})
			}
		}
		if len(bundle.XMP) > len(xmpPrefix) {
			xmpPayload := bundle.XMP
			if mode == ModeRemoveGPS {
				xmpPayload = stripXMPGPS(xmpPayload)
			}
			if len(xmpPayload) > len(xmpPrefix) {
				inject = append(inject, Segment{Marker: markerAPP1, Payload: xmpPayload})
			}
		}
		if len(bundle.IPTC) > 0 && mode == ModeKeep {
			// In remove_gps mode we drop IPTC to guarantee no location tags leak.
			inject = append(inject, Segment{Marker: markerAPP13, Payload: bundle.IPTC})
		} else if len(bundle.IPTC) > 0 && mode == ModeRemoveGPS {
			warnings = append(warnings, "IPTC segment dropped in remove_gps mode to prevent location leakage")
		}
	}
	// Preserve ICC profile across all modes (matching output color space).
	inject = append(inject, bundle.ICC...)

	var buf bytes.Buffer
	buf.Write(dstJPEG[:2]) // SOI

	i := 2
	injected := false
	for i < len(dstJPEG) {
		if dstJPEG[i] != 0xFF {
			// Remainder of image stream.
			if !injected {
				writeSegments(&buf, inject)
				injected = true
			}
			buf.Write(dstJPEG[i:])
			break
		}
		start := i
		for i < len(dstJPEG) && dstJPEG[i] == 0xFF {
			i++
		}
		if i >= len(dstJPEG) {
			buf.Write(dstJPEG[start:])
			break
		}
		m := dstJPEG[i]
		i++
		if m == markerSOS || m == markerEOI {
			if !injected {
				writeSegments(&buf, inject)
				injected = true
			}
			buf.Write(dstJPEG[start:])
			break
		}
		if i+2 > len(dstJPEG) {
			buf.Write(dstJPEG[start:])
			break
		}
		segLen := int(binary.BigEndian.Uint16(dstJPEG[i : i+2]))
		if segLen < 2 || i+segLen > len(dstJPEG) {
			buf.Write(dstJPEG[start:])
			break
		}
		segEnd := i + segLen

		// Drop existing APP1/APP2/APP13 from candidate so we never duplicate.
		if m == markerAPP1 || m == markerAPP2 || m == markerAPP13 {
			i = segEnd
			continue
		}

		// Keep APP0 (JFIF) first, then inject rebuilt metadata right after.
		buf.Write(dstJPEG[start:segEnd])
		if m == markerAPP0 && !injected {
			writeSegments(&buf, inject)
			injected = true
		}
		i = segEnd
	}

	if !injected {
		writeSegments(&buf, inject)
	}
	return buf.Bytes(), warnings, nil
}

func writeSegments(w io.Writer, segs []Segment) {
	var hdr [4]byte
	for _, s := range segs {
		length := len(s.Payload) + 2
		if length > 0xFFFF {
			continue
		}
		hdr[0] = 0xFF
		hdr[1] = s.Marker
		binary.BigEndian.PutUint16(hdr[2:4], uint16(length))
		_, _ = w.Write(hdr[:])
		_, _ = w.Write(s.Payload)
	}
}

func tiffByteOrder(tiff []byte) (binary.ByteOrder, bool) {
	if len(tiff) < 8 {
		return nil, false
	}
	if tiff[0] == 'I' && tiff[1] == 'I' {
		return binary.LittleEndian, true
	}
	if tiff[0] == 'M' && tiff[1] == 'M' {
		return binary.BigEndian, true
	}
	return nil, false
}

func readTIFFOrientation(tiff []byte) int {
	bo, ok := tiffByteOrder(tiff)
	if !ok {
		return 1
	}
	if bo.Uint16(tiff[2:4]) != 0x002A {
		return 1
	}
	ifd0 := int(bo.Uint32(tiff[4:8]))
	if ifd0+2 > len(tiff) {
		return 1
	}
	count := int(bo.Uint16(tiff[ifd0 : ifd0+2]))
	for i := 0; i < count; i++ {
		off := ifd0 + 2 + i*12
		if off+12 > len(tiff) {
			break
		}
		tag := bo.Uint16(tiff[off : off+2])
		if tag == 0x0112 { // Orientation
			typ := bo.Uint16(tiff[off+2 : off+4])
			if typ == 3 { // SHORT
				return int(bo.Uint16(tiff[off+8 : off+10]))
			}
		}
	}
	return 1
}

// rewriteEXIF copies the APP1 Exif payload, normalizes Orientation to 1,
// updates ImageWidth/ImageLength & ExifIFD PixelXDimension/PixelYDimension,
// clears the next-IFD pointer (removes stale embedded thumbnail),
// and optionally removes the GPS IFD pointer tag (0x8825) + zeroes its referenced data.
func rewriteEXIF(exifPayload []byte, removeGPS bool, outW, outH int) ([]byte, []string) {
	out := make([]byte, len(exifPayload))
	copy(out, exifPayload)
	if !bytes.HasPrefix(out, exifPrefix) {
		return out, nil
	}
	tiff := out[len(exifPrefix):]
	bo, ok := tiffByteOrder(tiff)
	if !ok || bo.Uint16(tiff[2:4]) != 0x002A {
		return out, []string{"invalid TIFF header in EXIF; kept as-is"}
	}

	ifd0 := int(bo.Uint32(tiff[4:8]))
	if ifd0+2 > len(tiff) {
		return out, []string{"truncated EXIF IFD0"}
	}
	count := int(bo.Uint16(tiff[ifd0 : ifd0+2]))
	var warnings []string

	// Walk IFD0 entries.
	for i := 0; i < count; i++ {
		off := ifd0 + 2 + i*12
		if off+12 > len(tiff) {
			break
		}
		tag := bo.Uint16(tiff[off : off+2])
		typ := bo.Uint16(tiff[off+2 : off+4])

		switch tag {
		case 0x0112: // Orientation -> 1
			if typ == 3 {
				bo.PutUint16(tiff[off+8:off+10], 1)
			}
		case 0x0100: // ImageWidth
			writeDimTag(bo, tiff[off+8:off+12], typ, uint32(outW))
		case 0x0101: // ImageLength
			writeDimTag(bo, tiff[off+8:off+12], typ, uint32(outH))
		case 0x8769: // ExifIFD pointer -> update PixelXDimension / PixelYDimension
			exifIFD := int(bo.Uint32(tiff[off+8 : off+12]))
			if exifIFD+2 <= len(tiff) {
				eCount := int(bo.Uint16(tiff[exifIFD : exifIFD+2]))
				for j := 0; j < eCount; j++ {
					eOff := exifIFD + 2 + j*12
					if eOff+12 > len(tiff) {
						break
					}
					eTag := bo.Uint16(tiff[eOff : eOff+2])
					eTyp := bo.Uint16(tiff[eOff+2 : eOff+4])
					if eTag == 0xA002 { // PixelXDimension
						writeDimTag(bo, tiff[eOff+8:eOff+12], eTyp, uint32(outW))
					} else if eTag == 0xA003 { // PixelYDimension
						writeDimTag(bo, tiff[eOff+8:eOff+12], eTyp, uint32(outH))
					}
				}
			}
		case 0x8825: // GPSInfo IFD pointer
			if removeGPS {
				gpsIFD := int(bo.Uint32(tiff[off+8 : off+12]))
				zeroGPSIFD(bo, tiff, gpsIFD)
				// Replace tag with inert value (0x0000) and zero pointer so no GPS data remains.
				bo.PutUint16(tiff[off:off+2], 0x0000)
				bo.PutUint16(tiff[off+2:off+4], 4)
				bo.PutUint32(tiff[off+4:off+8], 0)
				bo.PutUint32(tiff[off+8:off+12], 0)
			}
		}
	}

	// Clear next-IFD pointer to drop stale embedded thumbnail (IFD1).
	nextPtrOff := ifd0 + 2 + count*12
	if nextPtrOff+4 <= len(tiff) {
		bo.PutUint32(tiff[nextPtrOff:nextPtrOff+4], 0)
	}

	if removeGPS && hasGPSBytes(tiff) {
		warnings = append(warnings, "residual GPS bytes detected after EXIF scrub")
	}
	return out, warnings
}

func writeDimTag(bo binary.ByteOrder, dst []byte, typ uint16, val uint32) {
	if typ == 3 { // SHORT
		bo.PutUint16(dst[0:2], uint16(val))
		bo.PutUint16(dst[2:4], 0)
	} else if typ == 4 { // LONG
		bo.PutUint32(dst[0:4], val)
	}
}

func zeroGPSIFD(bo binary.ByteOrder, tiff []byte, gpsIFD int) {
	if gpsIFD <= 0 || gpsIFD+2 > len(tiff) {
		return
	}
	count := int(bo.Uint16(tiff[gpsIFD : gpsIFD+2]))
	for i := 0; i < count; i++ {
		off := gpsIFD + 2 + i*12
		if off+12 > len(tiff) {
			break
		}
		typ := bo.Uint16(tiff[off+2 : off+4])
		cnt := int(bo.Uint32(tiff[off+4 : off+8]))
		valSize := tiffTypeSize(typ) * cnt
		if valSize > 4 {
			dataOff := int(bo.Uint32(tiff[off+8 : off+12]))
			if dataOff > 0 && dataOff+valSize <= len(tiff) {
				for k := dataOff; k < dataOff+valSize; k++ {
					tiff[k] = 0
				}
			}
		}
		for k := off; k < off+12; k++ {
			tiff[k] = 0
		}
	}
	tiff[gpsIFD] = 0
	tiff[gpsIFD+1] = 0
}

func tiffTypeSize(typ uint16) int {
	switch typ {
	case 1, 2, 6, 7: // BYTE, ASCII, SBYTE, UNDEFINED
		return 1
	case 3, 8: // SHORT, SSHORT
		return 2
	case 4, 9, 11: // LONG, SLONG, FLOAT
		return 4
	case 5, 10, 12: // RATIONAL, SRATIONAL, DOUBLE
		return 8
	default:
		return 0
	}
}

func hasGPSBytes(tiff []byte) bool {
	bo, ok := tiffByteOrder(tiff)
	if !ok || bo.Uint16(tiff[2:4]) != 0x002A {
		return false
	}
	ifd0 := int(bo.Uint32(tiff[4:8]))
	if ifd0+2 > len(tiff) {
		return false
	}
	count := int(bo.Uint16(tiff[ifd0 : ifd0+2]))
	for i := 0; i < count; i++ {
		off := ifd0 + 2 + i*12
		if off+12 > len(tiff) {
			break
		}
		if bo.Uint16(tiff[off:off+2]) == 0x8825 && bo.Uint32(tiff[off+8:off+12]) != 0 {
			return true
		}
	}
	return false
}

var (
	xmpGPSAttrRe = regexp.MustCompile(`\s*exif:GPS[A-Za-z0-9_]*="[^"]*"`)
	xmpGPSTagRe  = regexp.MustCompile(`(?s)<exif:GPS[A-Za-z0-9_]*>.*?</exif:GPS[A-Za-z0-9_]*>`)
)

func stripXMPGPS(payload []byte) []byte {
	if !bytes.HasPrefix(payload, xmpPrefix) {
		return payload
	}
	xml := string(payload[len(xmpPrefix):])
	xml = xmpGPSAttrRe.ReplaceAllString(xml, "")
	xml = xmpGPSTagRe.ReplaceAllString(xml, "")
	// Trim blank lines introduced by stripping.
	var lines []string
	for _, line := range strings.Split(xml, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	out := make([]byte, 0, len(xmpPrefix)+len(xml))
	out = append(out, xmpPrefix...)
	out = append(out, []byte(strings.Join(lines, "\n"))...)
	return out
}
