package filesystem

import (
	"context"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
)

// sniffContentLength is the number of leading bytes the backend reads to
// classify a regular file whose extension it cannot map to a MIME type.
// net/http.DetectContentType inspects at most 512 bytes; reading 8 KiB leaves
// room for future detectors without a second remote round trip.
const sniffContentLength = 8 << 10

// needsMIMESniff reports whether a stat entry is a regular file that
// extension lookup cannot classify and that therefore needs content sniffing.
// Entries that already carry a specific MIME type (for example from a legacy
// adapter) keep it; the server still applies extension > detected >
// application/octet-stream.
func needsMIMESniff(name, entryType string, detected string) bool {
	if entryType != "file" {
		return false
	}
	value := mime.TypeByExtension(strings.ToLower(path.Ext(name)))
	if value != "" && value != "application/octet-stream" {
		return false
	}
	if parsed := normalizeDetectedMIME(detected); parsed != "" && parsed != "application/octet-stream" {
		return false
	}
	return true
}

func normalizeDetectedMIME(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "-" || strings.ContainsAny(value, "\r\n") {
		return ""
	}
	parsed, _, err := mime.ParseMediaType(value)
	if err != nil {
		return ""
	}
	return strings.ToLower(parsed)
}

// detectContentMIME classifies file content using the standard library only,
// with no target-side file(1) probe and no new module dependency. It returns
// the media type without parameters (for example "text/plain") or
// "application/octet-stream" when nothing matches.
func detectContentMIME(sample []byte) string {
	detected := http.DetectContentType(sample)
	parsed, _, err := mime.ParseMediaType(detected)
	if err != nil || parsed == "" {
		return "application/octet-stream"
	}
	return strings.ToLower(parsed)
}

// sniffStatMIME fills Entry.MIMEType for a regular file that the target-side
// metadata could not classify. The first 8 KiB are read through the existing
// content open path and classified with net/http.DetectContentType. A sniff
// failure is not fatal: the entry keeps its existing MIME type so listing and
// stat still succeed without a classification.
func (s *Service) sniffStatMIME(ctx context.Context, id string, root RootContext, clean string, entry Entry) Entry {
	if !needsMIMESniff(entry.Name, entry.Type, entry.MIMEType) {
		return entry
	}
	length := int64(sniffContentLength)
	if entry.Size != nil && *entry.Size < length {
		length = *entry.Size
	}
	if length <= 0 {
		entry.MIMEType = detectContentMIME(nil)
		return entry
	}
	reader, openErr := s.remote.OpenContent(ctx, id, root.AbsolutePath, clean, 0, length)
	if openErr != nil {
		return entry
	}
	defer reader.Close()
	sample, readErr := io.ReadAll(io.LimitReader(reader, length))
	if readErr != nil || len(sample) == 0 {
		return entry
	}
	entry.MIMEType = detectContentMIME(sample)
	return entry
}
