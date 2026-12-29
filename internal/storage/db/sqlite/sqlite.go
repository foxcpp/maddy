package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	maddystorage "github.com/foxcpp/maddy-storage"
	"github.com/foxcpp/maddy/framework/config"
	"github.com/foxcpp/maddy/framework/container"
	"github.com/foxcpp/maddy/framework/log"
	"github.com/foxcpp/maddy/framework/module"
	"github.com/foxcpp/maddy/framework/module/modules"
)

const modName = "storage.db.sqlite"

type DB struct {
	db maddystorage.DB

	c    *container.C
	name string
	log  *log.Logger

	path string
	cfg  maddystorage.SQLiteConfig

	migrateOnOpen bool
}

func New(c *container.C, _, name string) (module.Module, error) {
	return &DB{
		c:    c,
		name: name,
		log:  c.DefaultLogger.Sublogger(modName),
	}, nil
}

func (db *DB) Configure(inlineArgs []string, cfg *config.Map) error {
	switch len(inlineArgs) {
	case 0:
	case 1:
		db.path = inlineArgs[0]
	default:
		return errors.New("sqlite: too many arguments")
	}

	var mmapSizeRaw, cacheSizeRaw int64
	cfg.Duration("slow_log_threshold", false, false, time.Second, &db.cfg.SlowLogThreshold)
	cfg.Bool("migrate_on_open", false, true, &db.migrateOnOpen)
	cfg.Bool("disable_optimize_on_open", false, false, &db.cfg.DisableOptimizeOnOpen)
	cfg.Duration("optimize_period", false, false, 6*time.Hour, &db.cfg.OptimizePeriod)
	cfg.Bool("no_periodic_optimize", false, false, &db.cfg.NoPeriodicOptimize)
	cfg.DataSize("mmap_size", false, false, 4096*1024*1024, &mmapSizeRaw)   // rounded to MB.
	cfg.DataSize("cache_size", false, false, 4096*1024*1024, &cacheSizeRaw) // rounded to MB.
	cfg.Int("max_connections", false, false, 0, &db.cfg.MaxOpenConnections)

	if _, err := cfg.Process(); err != nil {
		return err
	}

	db.cfg.MMapSizeMB = int(mmapSizeRaw / 1024 * 1024)
	db.cfg.CacheSizeMB = int(cacheSizeRaw / 1024 * 1024)

	if len(db.path) == 0 {
		return errors.New("sqlite: missing required directive 'path'")
	}

	if !filepath.IsAbs(db.path) {
		db.path = filepath.Join(config.StateDirectory, db.path)
	}

	db.log.Println("using sqlite db at", db.path)

	var err error
	db.db, err = maddystorage.NewSQLite(db.path, db.cfg)
	return err
}

func (db *DB) Name() string {
	return modName
}

func (db *DB) InstanceName() string {
	return db.name
}

func (db *DB) Start() error {
	if db.migrateOnOpen {
		return db.db.MigrationsUp(context.TODO())
	}

	return nil
}

func (db *DB) Stop() error {
	return db.db.Close()
}

func (db *DB) GetDB() maddystorage.DB {
	return db.db
}

func init() {
	modules.Register(modName, New)
}
