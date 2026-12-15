package moduleimapsql2

import maddystorage "github.com/foxcpp/maddy-storage"

// maddy-storage relies on exact types being preserved (e.g. *sqlite.DB) without wrapping
// (maddy module wrapper), therefore we need to indirect to return the exact type.

// DB is the DB implementation for maddy-storage.
type DB interface {
	GetDB() maddystorage.DB
}

// BlobStore is the blob storage implementation for maddy-storage.
type BlobStore interface {
	GetBlobStore() maddystorage.BlobStore
}

type Locker interface {
	GetLocker() maddystorage.Locker
}
