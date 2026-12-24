package storage

import "github.com/foxcpp/maddy-storage"

// maddy-storage relies on exact types being preserved (e.g. *sqlite.DB) without wrapping
// (maddy module wrapper), therefore we need to indirect to return the exact type.

const DBNamespace = "storage.db"

// DB is the DB implementation for maddy-storage.
type DB interface {
	GetDB() maddystorage.DB
}

const BlobStoreNamespace = "storage.blob"

// BlobStore is the blob storage implementation for maddy-storage.
type BlobStore interface {
	GetBlobStore() maddystorage.BlobStore
}

const LockerNamespace = "storage.locker"

type Locker interface {
	GetLocker() maddystorage.Locker
}
