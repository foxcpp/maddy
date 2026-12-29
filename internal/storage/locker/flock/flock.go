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

func (s *Store) Configure(inlineArgs []string, cfg *config.Map) error {
	switch len(inlineArgs) {
	case 0:
	case 1:
		s.path = inlineArgs[0]
	default:
		return errors.New("fs: too many arguments")
	}

	if _, err := cfg.Process(); err != nil {
		return err
	}

	if len(s.path) == 0 {
		return errors.New("fs: missing required directive 'path'")
	}

	if !filepath.IsAbs(s.path) {
		s.path = filepath.Join(config.RuntimeDirectory, s.path)
	}

	s.log.Println("using directory at", s.path)

	if err := os.MkdirAll(s.path, 0700); err != nil {
		return err
	}

	var err error
	s.Locker, err = maddystorage.NewFSLocker(s.path)
	return err
}

func (s *Store) Name() string {
	return modName
}

func (s *Store) InstanceName() string {
	return s.name
}

func init() {
	modules.Register(modName, New)
}
