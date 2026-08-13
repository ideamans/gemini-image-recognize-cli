package imageprep

import "encoding/binary"

// orientationFromEXIF returns the EXIF orientation of a JPEG (1-8), or 1 when
// there is none.
//
// This is hand-rolled rather than pulled from a library because it is the only
// EXIF tag that matters here: the stored pixels of a phone photo are usually
// sideways, and re-encoding drops the metadata that told the viewer to rotate
// it. Everything else in EXIF is irrelevant to the model.
func orientationFromEXIF(data []byte) int {
	const defaultOrientation = 1

	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return defaultOrientation
	}

	// Walk the JPEG segment headers looking for APP1.
	offset := 2
	for offset+4 <= len(data) {
		if data[offset] != 0xFF {
			return defaultOrientation
		}
		marker := data[offset+1]
		// Start of scan: image data follows, no more metadata segments.
		if marker == 0xDA || marker == 0xD9 {
			return defaultOrientation
		}
		length := int(binary.BigEndian.Uint16(data[offset+2 : offset+4]))
		if length < 2 || offset+2+length > len(data) {
			return defaultOrientation
		}
		segment := data[offset+4 : offset+2+length]
		if marker == 0xE1 && len(segment) >= 6 && string(segment[:6]) == "Exif\x00\x00" {
			if value, ok := orientationFromTIFF(segment[6:]); ok {
				return value
			}
			return defaultOrientation
		}
		offset += 2 + length
	}
	return defaultOrientation
}

func orientationFromTIFF(tiff []byte) (int, bool) {
	if len(tiff) < 8 {
		return 0, false
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0, false
	}
	if order.Uint16(tiff[2:4]) != 42 {
		return 0, false
	}

	ifdOffset := int(order.Uint32(tiff[4:8]))
	if ifdOffset < 8 || ifdOffset+2 > len(tiff) {
		return 0, false
	}
	count := int(order.Uint16(tiff[ifdOffset : ifdOffset+2]))
	entries := tiff[ifdOffset+2:]
	if count*12 > len(entries) {
		return 0, false
	}

	const orientationTag = 0x0112
	const typeShort = 3
	for i := range count {
		entry := entries[i*12 : i*12+12]
		if order.Uint16(entry[0:2]) != orientationTag {
			continue
		}
		if order.Uint16(entry[2:4]) != typeShort {
			return 0, false
		}
		// A SHORT fits in the value field, so it is stored inline rather than
		// at an offset.
		value := int(order.Uint16(entry[8:10]))
		if value < 1 || value > 8 {
			return 0, false
		}
		return value, true
	}
	return 0, false
}
