package postgresql

import (
	"context"
	"errors"
	"time"

	maddystorage "github.com/foxcpp/maddy-storage"
	"github.com/foxcpp/maddy/framework/config"
	"github.com/foxcpp/maddy/framework/container"
	"github.com/foxcpp/maddy/framework/log"
	"github.com/foxcpp/maddy/framework/module"
	"github.com/foxcpp/maddy/framework/module/modules"
)

const modName = "storage.db.postgresql"

type DB struct {
	db maddystorage.DB

	c    *container.C
	name string
	log  *log.Logger

	dsn           string
	cfg           maddystorage.PostgresConfig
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
		db.dsn = inlineArgs[0]
	default:
		return errors.New("postgresql: too many arguments")
	}

	cfg.String("dsn", false, false, db.dsn, &db.dsn)
	cfg.Duration("slow_log_threshold", false, false, time.Second, &db.cfg.SlowLogThreshold)
	cfg.Bool("migrate_on_open", false, true, &db.migrateOnOpen)
	cfg.Int("max_connections", false, false, 0, &db.cfg.MaxOpenConnections)

	if _, err := cfg.Process(); err != nil {
		return err
	}

	if len(db.dsn) == 0 {
		return errors.New("postgresql: missing required directive 'dsn'")
	}

	var err error
	db.db, err = maddystorage.NewPostgres(db.dsn, db.cfg)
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
