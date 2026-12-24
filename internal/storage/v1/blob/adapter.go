package blobv1

import (
	"context"
	"errors"
	"io"

	maddystorage "github.com/foxcpp/maddy-storage"
	"github.com/foxcpp/maddy/framework/module"
)

type Adapter struct {
	Store maddystorage.BlobStore
}

func (a Adapter) Create(ctx context.Context, key string, _ int64) (module.Blob, error) {
	aw, err := a.Store.Create(ctx, key)
	if err != nil {
		return nil, err
	}
	return adaptedBlob{abortableWriter: aw}, nil
}

func (a Adapter) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	rc, err := a.Store.Open(ctx, key)
	if err != nil {
		if errors.Is(err, maddystorage.ErrBlobNotFound) {
			return nil, module.ErrNoSuchBlob
		}
		return nil, err
	}
	return rc, nil
}

func (a Adapter) Delete(ctx context.Context, keys []string) error {
	for _, k := range keys {
		if err := a.Store.Delete(ctx, k); err != nil {
			return err
		}
	}
	return nil
}

type abortableWriter interface {
	io.WriteCloser
	Abort() error
}

type adaptedBlob struct {
	abortableWriter
}

func (a adaptedBlob) Sync() error {
	return nil // no-op, done implicitly
}
