package flock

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
)

const modName = "storage.locker.flock"

type Store struct {
	maddystorage.Locker

	c    *container.C
	name string
	log  *log.Logger

	path string
}

func New(c *container.C, _, name string) (module.Module, error) {
	return &Store{
		c:    c,
		name: name,
		log:  c.DefaultLogger.Sublogger(modName),
	}, nil
}

func (db *Store) Configure(inlineArgs []string, cfg *config.Map) error {
	switch len(inlineArgs) {
	case 0:
	case 1:
		db.path = inlineArgs[0]
	default:
		return errors.New("fs: too many arguments")
	}

	if _, err := cfg.Process(); err != nil {
		return err
	}

	if len(db.path) == 0 {
		return errors.New("fs: missing required directive 'path'")
	}

	if !filepath.IsAbs(db.path) {
		db.path = filepath.Join(config.RuntimeDirectory, db.path)
	}

	if err := os.MkdirAll(db.path, 0600); err != nil {
		return err
	}

	var err error
	db.Locker, err = maddystorage.NewFSLocker(db.path)
	return err
}

func (db *Store) Name() string {
	return modName
}

func (db *Store) InstanceName() string {
	return db.name
}

func init() {
	modules.Register(modName, New)
}
