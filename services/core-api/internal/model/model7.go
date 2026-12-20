package model

import "time"

// Phase 31: media pipeline + premium site template.
//
// Media is a tenant-owned binary asset (site imagery — hero, service
// cards). Uploads are JSON base64 through POST /v1/media (JSON keeps the
// API shape uniform; ~8 MB decoded cap), stored in Postgres bytea with
// tenant RLS, and served PUBLICLY at /site/{slug}/media/{id} — the public
// site is the only consumer, so the serving path is tenant-scoped through
// the URL slug and carries long cache headers (ids are uuids; content is
// immutable per id).
type Media struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenant_id"`
	Kind        string    `json:"kind"` // hero | service | misc
	ContentType string    `json:"content_type"`
	Data        []byte    `json:"-"` // never API-serialized
	SizeBytes   int       `json:"size_bytes"`
	CreatedAt   time.Time `json:"created_at"`
	// Phase 49 (OpenDAL): when StorageKey is set the bytes live in object
	// storage via the blob-adapter (storage key "media/{id}"); Data is then
	// empty in the row and hydrated on read. StorageEngine records the
	// provenance ("opendal"); legacy rows have both fields empty and carry
	// inline bytes (postgres-bytea / memory).
	StorageKey    string `json:"storage_key,omitempty"`
	StorageEngine string `json:"storage_engine,omitempty"`
}

const (
	MediaKindHero    = "hero"
	MediaKindService = "service"
	// MediaKindSoundscape: a ride's rendered music (Phase 59). Served only through the rider's track link; never
	// listed in the media library or served on the public site.
	MediaKindSoundscape = "soundscape"
	// MediaKindSoundscapePhoto: the rider's photo behind a photo song (cover art), deleted with the audio.
	MediaKindSoundscapePhoto = "soundscape_photo"
	MediaKindMisc            = "misc"
)

// MaxMediaBytes caps a single upload (decoded). 8 MB covers high-quality
// hero photography while keeping bytea rows and the JSON request body
// (~33% base64 overhead) within sane memory bounds for the inline store.
const MaxMediaBytes = 8 << 20

// MediaContentTypes is the accepted upload set. SVG is deliberately
// excluded — scriptable markup served from the platform origin is an XSS
// surface; raster formats only.
var MediaContentTypes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/webp": true,
}

// MediaPrivate: a rider's song audio and photo belong to the rider. They are served only through the rider's
// track link, never listed in the media library, used as a site or catalog image, or served by id.
func MediaPrivate(kind string) bool {
	return kind == MediaKindSoundscape || kind == MediaKindSoundscapePhoto
}
