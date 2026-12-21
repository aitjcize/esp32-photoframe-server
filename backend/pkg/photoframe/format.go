package photoframe

import (
	"strconv"
	"strings"
)

// Media types of the formats the server can send a frame.
const (
	MediaTypeEPDGZ = "application/x-epdgz"
	MediaTypePNG   = "image/png"
)

// Output formats, as epaper-image-convert names them.
const (
	FormatEPDGZ = "epdgz"
	FormatPNG   = "png"
)

// NegotiateFormat picks the format to send from an Accept header (or the
// image_accept a frame reports): the one with the higher q, epdgz on a tie.
// image/* counts for PNG; */* says nothing. When accept names neither, or
// refuses both, it falls back to the firmware version, never to a refused
// epdgz.
func NegotiateFormat(accept, version string) string {
	qEPDGZ, qPNG, qImage := -1.0, -1.0, -1.0
	for _, part := range strings.Split(accept, ",") {
		params := strings.Split(part, ";")
		q := 1.0
		for _, p := range params[1:] {
			k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && f >= 0 {
					q = f
				}
			}
		}
		switch strings.ToLower(strings.TrimSpace(params[0])) {
		case MediaTypeEPDGZ:
			qEPDGZ = q
		case MediaTypePNG:
			qPNG = q
		case "image/*":
			qImage = q
		}
	}
	if qPNG < 0 {
		qPNG = qImage
	}
	if qEPDGZ > 0 || qPNG > 0 {
		if qEPDGZ >= qPNG {
			return FormatEPDGZ
		}
		return FormatPNG
	}
	if qEPDGZ != 0 && SupportsEPDGZ(version) {
		return FormatEPDGZ
	}
	return FormatPNG
}
