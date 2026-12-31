package server

// 2026-12-16: photo songs — a song about the rider from a photo.
//
//	POST /v1/track/{token}/soundscape/photo   rider's selfie   {"tone":"hype"|"roast","image_base64":"..."}
//	POST /v1/trips/{token}/soundscape/photo   chauffeur's shot {"tone":..., "image_base64":..., "rider_agreed":true}
//	GET  /v1/track/{token}/soundscape/photo   the song's cover photo (rider only)
//
// The photo is kept as the track's cover and deleted with the audio after the ride.

import (
	"encoding/base64"
	"net/http"

	"concierge-engine/services/core-api/internal/httpx"
)

func (h *handlers) registerPhotoSong(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/track/{token}/soundscape/photo", h.trackPhotoSong)
	mux.HandleFunc("GET /v1/track/{token}/soundscape/photo", h.trackSongPhoto)
	mux.HandleFunc("POST /v1/trips/{token}/soundscape/photo", h.tripPhotoSong)
}

type photoSongBody struct {
	Tone        string `json:"tone"`
	ImageBase64 string `json:"image_base64"`
	RiderAgreed bool   `json:"rider_agreed"`
}

func decodePhotoSong(w http.ResponseWriter, r *http.Request) (*photoSongBody, []byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, uploadMaxBody)
	var body photoSongBody
	if err := httpx.Decode(r, &body); err != nil {
		return nil, nil, err
	}
	img, err := base64.StdEncoding.DecodeString(body.ImageBase64)
	if err != nil {
		return nil, nil, httpx.ErrValidation
	}
	return &body, img, nil
}

// bookingClient resolves an assignment to its booking and the rider (client) on it.
func (h *handlers) bookingClient(r *http.Request, tid, assignmentID string) (string, string, error) {
	assignments, err := h.svc.Store.Dispatch().ListAssignments(r.Context(), tid)
	if err != nil {
		return "", "", err
	}
	for _, a := range assignments {
		if a.ID != assignmentID {
			continue
		}
		b, err := h.svc.Store.Bookings().Get(r.Context(), tid, a.BookingID)
		if err != nil {
			return "", "", err
		}
		sr, err := h.svc.Store.Requests().Get(r.Context(), tid, b.RequestID)
		if err != nil {
			return "", "", err
		}
		return b.ID, sr.ClientID, nil
	}
	return "", "", httpx.ErrNotFound
}

func (h *handlers) photoSong(w http.ResponseWriter, r *http.Request, tid, assignmentID, by string) {
	body, img, err := decodePhotoSong(w, r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	bookingID, clientID, err := h.bookingClient(r, tid, assignmentID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if _, err := h.svc.Music.PhotoRecompose(r.Context(), tid, bookingID, clientID, by, body.Tone, img,
		body.RiderAgreed); err != nil {
		httpx.WriteError(w, err)
		return
	}
	v, err := h.svc.Music.View(r.Context(), tid, bookingID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	h.soundscapeJSON(w, http.StatusAccepted, v, "")
}

func (h *handlers) trackPhotoSong(w http.ResponseWriter, r *http.Request) {
	tid, assignmentID, err := h.svc.Trips.ClientAssignment(r.Context(), r.PathValue("token"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	h.photoSong(w, r, tid, assignmentID, "rider")
}

func (h *handlers) tripPhotoSong(w http.ResponseWriter, r *http.Request) {
	tid, assignmentID, err := h.svc.Trips.ParseToken(r.PathValue("token"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	h.photoSong(w, r, tid, assignmentID, "chauffeur")
}

func (h *handlers) trackSongPhoto(w http.ResponseWriter, r *http.Request) {
	tid, bookingID, err := h.trackBooking(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	md, err := h.svc.Music.Photo(r.Context(), tid, bookingID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.Header().Set("Content-Type", md.ContentType)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(md.Data)
}
