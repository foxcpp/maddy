package postgresql

import (
	maddystorage "github.com/foxcpp/maddy-storage"
	"github.com/foxcpp/maddy/framework/config"
	modconfig "github.com/foxcpp/maddy/framework/config/module"
	"github.com/foxcpp/maddy/framework/container"
	"github.com/foxcpp/maddy/framework/log"
	"github.com/foxcpp/maddy/framework/module"
	"github.com/foxcpp/maddy/framework/module/modules"
	"github.com/foxcpp/maddy/framework/module/storage"
)

const modName = "storage.locker.postgresql"

type Locker struct {
	maddystorage.Locker

	db storage.DB

	c    *container.C
	name string
	log  *log.Logger
}

func New(c *container.C, _, name string) (module.Module, error) {
	return &Locker{
		c:    c,
		name: name,
		log:  c.DefaultLogger.Sublogger(modName),
	}, nil
}

func (l *Locker) Configure(inlineArgs []string, cfg *config.Map) error {
	lockerCfg := maddystorage.DefaultLockerConfig()

	cfg.Duration("ttl", false, false, lockerCfg.TTL, &lockerCfg.TTL)
	modconfig.Module[storage.DB](cfg, "db", false, len(inlineArgs) == 0,
		"storage.db", nil, &l.db)

	if _, err := cfg.Process(); err != nil {
		return err
	}

	var err error
	l.Locker, err = maddystorage.NewPostgresLocker(l.db.GetDB(), lockerCfg)
	return err
}

func (l *Locker) Name() string {
	return modName
}

func (l *Locker) InstanceName() string {
	return l.name
}

func init() {
	modules.Register(modName, New)
}
