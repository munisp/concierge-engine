package store

// 2026-12-15: when the media row is refused (a database check, the database down) the object already written to
// the blob store must be removed again, or it stays on disk and in every backup with nothing pointing at it.

import (
	"context"
	"errors"
	"testing"

	"concierge-engine/services/core-api/internal/blobstore"
	"concierge-engine/services/core-api/internal/model"
)

type refusingMedia struct{ MediaStore }

func (refusingMedia) Put(context.Context, *model.Media) error {
	return errors.New("check constraint violated")
}

type refusingStore struct{ Store }

func (s refusingStore) Media() MediaStore { return refusingMedia{s.Store.Media()} }

func TestBlobMediaRemovesObjectWhenRowRefused(t *testing.T) {
	fake := newFakeBlobAdapter(t)
	st := WithBlobMedia(refusingStore{NewMemory()}, blobstore.New(fake.srv.URL))
	md := testMedia("t-orphan", "m-orphan", []byte("ID3-audio"))
	if err := st.Media().Put(context.Background(), md); err == nil {
		t.Fatal("a refused row must fail the Put")
	}
	if fake.has("t-orphan", MediaObjectKey("m-orphan")) {
		t.Fatal("object left in the blob store after its row was refused")
	}
	if string(md.Data) != "ID3-audio" || md.StorageKey != "" {
		t.Fatalf("caller's media should be left as it was: key=%q data=%q", md.StorageKey, md.Data)
	}
}
