package webapp

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"time"

	calibreplugin "github.com/justin-hayes/mouseion/calibre-plugin"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/webauth"
	koreaderplugin "github.com/justin-hayes/mouseion/koreader"
)

const deviceRevokedNotice = "Device revoked. Its credential no longer works; add a new Device to sync again."

const calibreLibraryRevokedNotice = "Calibre library revoked. Its credential no longer works; add a new Calibre library to push again."

const calibreLibraryNameError = "Enter a Calibre library name of 1 to 60 characters."

const deviceNameError = "Enter a Device name of 1 to 60 characters."

// deviceReadSpanNoticeWindow is how recently a Device must have read, and sent
// no Read span, for the Devices page to ask for a plugin update.
const deviceReadSpanNoticeWindow = 7 * 24 * time.Hour

// devices lists the learner's Devices with the form to add one.
func (h *Handler) devices(w http.ResponseWriter, r *http.Request) {
	view := DevicesView{}
	switch r.URL.Query().Get("notice") {
	case "revoked":
		view.Notice = deviceRevokedNotice
	case "calibre-revoked":
		view.Notice = calibreLibraryRevokedNotice
	case documentLinkedNoticeKey:
		view.Notice = documentLinkedNotice
	case documentUnlinkedNoticeKey:
		view.Notice = documentUnlinkedNotice
	case documentDismissedNoticeKey:
		view.Notice = documentDismissedNotice
	}
	view.ErrorMessage = devicesRefusalCopy[r.URL.Query().Get("error")]
	h.renderDevices(w, r, http.StatusOK, view)
}

// revokeDevice revokes the learner's Device and redirects back to the list. An
// unknown, foreign or already revoked Device is not found.
func (h *Handler) revokeDevice(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	err := h.services.Store.Devices.RevokeDevice(r.Context(), user(r).ID, r.PathValue("id"))
	if errors.Is(err, auth.ErrDeviceNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	redirect(w, r, "/devices?notice=revoked")
}

// revokeCalibreLibrary revokes the learner's Calibre library and redirects back
// to the list. An unknown, foreign or already revoked library is not found.
func (h *Handler) revokeCalibreLibrary(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	err := h.services.Store.CalibreLibraries.RevokeCalibreLibrary(r.Context(), user(r).ID, r.PathValue("id"))
	if errors.Is(err, auth.ErrCalibreLibraryNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	redirect(w, r, "/devices?notice=calibre-revoked")
}

// addDevice issues a Device credential and renders it in the response itself:
// there is no redirect, so the password never reaches a URL or a later load.
func (h *Handler) addDevice(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	name := r.FormValue("name")
	credential, err := h.services.Store.Devices.IssueDevice(r.Context(), user(r).ID, name)
	if errors.Is(err, auth.ErrInvalidDeviceName) {
		h.renderDevices(w, r, http.StatusUnprocessableEntity, DevicesView{ErrorMessage: deviceNameError, Name: name})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	h.renderDevices(w, r, http.StatusOK, DevicesView{Issued: &credential, KosyncAddress: kosyncAddress(r)})
}

// addCalibreLibrary issues a Calibre library credential and renders it in the
// response itself, like addDevice: no redirect, so the password never reaches
// a URL or a later load.
func (h *Handler) addCalibreLibrary(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	name := r.FormValue("name")
	credential, err := h.services.Store.CalibreLibraries.IssueCalibreLibrary(r.Context(), user(r).ID, name)
	if errors.Is(err, auth.ErrInvalidCalibreLibraryName) {
		h.renderDevices(w, r, http.StatusUnprocessableEntity, DevicesView{CalibreErrorMessage: calibreLibraryNameError, CalibreName: name})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	h.renderDevices(w, r, http.StatusOK, DevicesView{IssuedLibrary: &credential, MouseionAddress: mouseionAddress(r)})
}

// calibrePluginZip serves the Calibre plugin, packed from the files embedded in
// the server so the download always matches the version it expects.
func (h *Handler) calibrePluginZip(w http.ResponseWriter, _ *http.Request) {
	data, err := calibreplugin.Zip()
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+calibreplugin.Filename+`"`)
	if _, err := w.Write(data); err != nil {
		log.Printf("mouseion: write Calibre plugin zip: %v", err)
	}
}

// koreaderPluginZip serves the KOReader plugin, packed from the files embedded
// in the server so the download always matches the version it expects.
func (h *Handler) koreaderPluginZip(w http.ResponseWriter, _ *http.Request) {
	data, err := koreaderplugin.Zip()
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+koreaderplugin.Filename+`"`)
	if _, err := w.Write(data); err != nil {
		log.Printf("mouseion: write KOReader plugin zip: %v", err)
	}
}

// requestAddress is this server's address at path, over the scheme the
// request arrived on.
func requestAddress(r *http.Request, path string) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return (&url.URL{Scheme: scheme, Host: r.Host, Path: path}).String()
}

// mouseionAddress is this server's address as the Calibre plugin is given it.
func mouseionAddress(r *http.Request) string { return requestAddress(r, "") }

// kosyncAddress is the kosync server address a learner enters in KOReader.
func kosyncAddress(r *http.Request) string { return requestAddress(r, "/kosync") }

// opdsAddress is the Reading feed address a learner adds to KOReader's OPDS
// catalogs.
func opdsAddress(r *http.Request) string { return requestAddress(r, webauth.OPDSPrefix) }

func (h *Handler) renderDevices(w http.ResponseWriter, r *http.Request, status int, view DevicesView) {
	u := user(r)
	devices, err := h.services.Store.Devices.ListDevices(r.Context(), u.ID)
	if err != nil {
		fail(w, err)
		return
	}
	libraries, err := h.services.Store.CalibreLibraries.ListCalibreLibraries(r.Context(), u.ID)
	if err != nil {
		fail(w, err)
		return
	}
	view.Devices = devices
	if h.services.Store.DeviceReadSpans != nil {
		ids, err := h.services.Store.DeviceReadSpans.DevicesWithoutReadSpans(r.Context(), u.ID, h.now().Add(-deviceReadSpanNoticeWindow))
		if err != nil {
			// The notice is advisory: a check that fails leaves the page and
			// every Device working, with no notice.
			log.Printf("mouseion: check which Devices send no Read spans: %v", err)
		} else {
			view.PluginUpdateDevices = make(map[string]bool, len(ids))
			for _, id := range ids {
				view.PluginUpdateDevices[id] = true
			}
		}
	}
	view.CalibreLibraries = libraries
	view.PluginVersion = webauth.CalibrePluginVersion
	view.KoreaderPluginVersion = webauth.KoreaderPluginVersion
	view.ReadingFeedAddress = opdsAddress(r)
	if view.Unlinked, err = h.loadUnlinkedDocuments(r, u.ID); err != nil {
		fail(w, err)
		return
	}
	if view.Ambiguous, err = h.loadAmbiguousDocuments(r, u.ID); err != nil {
		fail(w, err)
		return
	}
	if view.Confirmed, err = h.loadConfirmedLinks(r, u.ID); err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	render(w, r, DevicesPage(u, h.csrf(w, r), view))
}

func deviceLastSeen(device domain.Device) string {
	if device.LastSeenAt == nil || device.LastSeenAt.IsZero() {
		return "Never"
	}
	return completedAtLabel(device.LastSeenAt)
}

func calibreLibraryLastPush(library domain.CalibreLibrary) string {
	if library.LastPushAt == nil || library.LastPushAt.IsZero() {
		return "Never"
	}
	return completedAtLabel(library.LastPushAt)
}
