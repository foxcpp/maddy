package s3

import (
	"fmt"

	maddystorage "github.com/foxcpp/maddy-storage"
	"github.com/foxcpp/maddy/framework/config"
	"github.com/foxcpp/maddy/framework/container"
	"github.com/foxcpp/maddy/framework/log"
	"github.com/foxcpp/maddy/framework/module"
	"github.com/foxcpp/maddy/framework/module/modules"
	"github.com/foxcpp/maddy/framework/module/storage"
	blobv1 "github.com/foxcpp/maddy/internal/storage/v1/blob"
)

const modName = "storage.blob.s3"

type Store struct {
	blobv1.Adapter

	store maddystorage.BlobStore

	c    *container.C
	name string
	log  *log.Logger

	endpoint     string
	bucketName   string
	objectPrefix string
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
	if len(inlineArgs) != 0 {
		return fmt.Errorf("%s: expected 0 arguments", modName)
	}

	storeCfg := maddystorage.S3StoreConfig{}
	cfg.String("endpoint", false, true, "", &storeCfg.Endpoint)
	cfg.Bool("secure", false, true, &storeCfg.Secure)
	cfg.String("access_key", false, true, "", &storeCfg.AccessKey)
	cfg.String("secret_key", false, true, "", &storeCfg.SecretKey)
	cfg.String("bucket", false, true, "", &storeCfg.Bucket)
	cfg.String("region", false, false, "", &storeCfg.Region)
	cfg.String("object_prefix", false, false, "", &storeCfg.Prefix)
	cfg.Enum("creds", false, false, []string{
		maddystorage.S3CredsAccessKey,
		maddystorage.S3CredsFileAWS,
		maddystorage.S3CredsFileMinio,
		maddystorage.S3CredsIAM,
	}, maddystorage.S3CredsAccessKey, &storeCfg.CredsType)

	if _, err := cfg.Process(); err != nil {
		return err
	}
	if s.endpoint == "" {
		return fmt.Errorf("%s: endpoint not set", modName)
	}

	var err error
	s.store, err = maddystorage.NewS3Store(storeCfg)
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
