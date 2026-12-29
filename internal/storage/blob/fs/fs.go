package fs

import (
	"errors"
	"os"
	"path/filepath"

	maddystorage "github.com/foxcpp/maddy-storage"
	"github.com/foxcpp/maddy/framework/config"
	"github.com/foxcpp/maddy/framework/container"
	"github.com/foxcpp/maddy/framework/log"
	"github.com/foxcpp/maddy/framework/module"
	"github.com/foxcpp/maddy/framework/module/modules"
	"github.com/foxcpp/maddy/framework/module/storage"
	blobv1 "github.com/foxcpp/maddy/internal/storage/v1/blob"
)

const modName = "storage.blob.fs"

type Store struct {
	blobv1.Adapter

	store maddystorage.BlobStore

	c    *container.C
	name string
	log  *log.Logger

	path string
}

var (
	_ storage.BlobStore = &Store{}
	_ module.BlobStore  = &Store{}
)

func New(c *container.C, _, name string) (module.Module, error) {
	return &Store{
		c:    c,
		name: name,
		log:  c.DefaultLogger.Sublogger(modName),
	}, nil
}

func (s *Store) Configure(inlineArgs []string, cfg *config.Map) error {
	switch len(inlineArgs) {
	case 0:
	case 1:
		s.path = inlineArgs[0]
	default:
		return errors.New("fs: too many arguments")
	}

	cfg.String("root", false, false, s.path, &s.path)
	if _, err := cfg.Process(); err != nil {
		return err
	}

	if len(s.path) == 0 {
		return errors.New("fs: missing required directive 'path'")
	}

	if !filepath.IsAbs(s.path) {
		s.path = filepath.Join(config.StateDirectory, s.path)
	}

	s.log.Println("using directory at", s.path)

	if err := os.MkdirAll(s.path, 0700); err != nil {
		return err
	}

	var err error
	s.store, err = maddystorage.NewFSStore(s.path)
	s.Adapter.Store = s.store
	return err
}

func (s *Store) Name() string {
	return modName
}

func (s *Store) InstanceName() string {
	return s.name
}

func (s *Store) GetBlobStore() maddystorage.BlobStore {
	return s.store
}

func init() {
	modules.Register(modName, New)
}
