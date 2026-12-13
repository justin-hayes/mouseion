package webauth

import (
	"net/http"
	"time"
)

// KoreaderPrefix is where the KOReader plugin surface is mounted on the outer
// mux.
const KoreaderPrefix = "/koreader/v1"

// KoreaderPluginVersion is the KOReader plugin version this server expects.
// koreader/mouseion.koplugin/mouseion_version.lua holds the same value.
const KoreaderPluginVersion = "0.7.0"

// NewKoreader returns the KOReader plugin surface for Device credentials,
// stamping every record with now. Like kosync it is mounted outside the
// session-authenticated mux: it carries no CSRF token and no cookie, only the
// plugin's credential headers (ADR 0143).
func NewKoreader(devices DeviceAuthenticator, lookups LookupStore, pageVisits PageVisitStore, highlights HighlightStore, readSpans ReadSpanStore, bookStatuses BookStatusStore, now func() time.Time) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("POST /lookups", RequireDevice(devices, http.HandlerFunc(koreaderLookups{store: lookups, now: now}.postLookups)))
	mux.Handle("POST /highlights", RequireDevice(devices, http.HandlerFunc(koreaderHighlights{store: highlights, now: now}.postHighlights)))
	mux.Handle("POST /page-visits", RequireDevice(devices, http.HandlerFunc(koreaderPageVisits{store: pageVisits, now: now}.postPageVisits)))
	mux.Handle("POST /read-spans", RequireDevice(devices, http.HandlerFunc(koreaderReadSpans{store: readSpans, now: now}.postReadSpans)))
	mux.Handle("POST /book-statuses", RequireDevice(devices, http.HandlerFunc(koreaderBookStatuses{store: bookStatuses, now: now}.postBookStatuses)))
	mux.Handle("GET /plugin", RequireDevice(devices, http.HandlerFunc(koreaderPlugin)))
	return http.StripPrefix(KoreaderPrefix, mux)
}

func koreaderPlugin(w http.ResponseWriter, _ *http.Request) {
	writeDeviceJSON(w, http.StatusOK, map[string]string{"expected_version": KoreaderPluginVersion})
}
