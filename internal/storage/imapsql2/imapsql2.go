package imapsql2

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/foxcpp/maddy-storage"
	"github.com/foxcpp/maddy-storage/pkg/delivery"
	"github.com/foxcpp/maddy-storage/pkg/imap2"
	"github.com/foxcpp/maddy-storage/pkg/managed"
	"github.com/foxcpp/maddy/framework/config"
	modconfig "github.com/foxcpp/maddy/framework/config/module"
	"github.com/foxcpp/maddy/framework/container"
	"github.com/foxcpp/maddy/framework/log"
	"github.com/foxcpp/maddy/framework/module"
	"github.com/foxcpp/maddy/framework/module/modules"
	"github.com/foxcpp/maddy/framework/module/storage"
	"github.com/foxcpp/maddy/framework/module/storage/imapsql2"
	"github.com/foxcpp/maddy/internal/authz"
)

const modName = "storage.imapsql2"

type Storage struct {
	instName string

	store    *maddystorage.Container
	imap     *imap2.Backend
	imapOpts *imapserver.Options
	delivery *delivery.Container
	manage   *managed.Container

	log *log.Logger

	filters module.IMAPFilter

	deliveryMap       module.Table
	deliveryNormalize authz.NormalizeFunc
	autoCreateAcct    bool
}

var (
	_ storage.Storage        = &Storage{}
	_ storage.ManagedStorage = &Storage{}
)

func (store *Storage) Name() string         { return modName }
func (store *Storage) InstanceName() string { return store.instName }

func New(c *container.C, _, instName string) (module.Module, error) {
	store := &Storage{
		instName: instName,
		log:      c.DefaultLogger.Sublogger(modName),
	}
	return store, nil
}

func (store *Storage) Configure(inlineArgs []string, cfg *config.Map) error {
	var (
		storeComps = maddystorage.Components{}
		storeCfg   = maddystorage.Default()

		db        moduleimapsql2.DB
		blobStore moduleimapsql2.BlobStore
		tempStore moduleimapsql2.BlobStore
		locker    moduleimapsql2.Locker

		ioDebug bool
	)

	cfg.Bool("debug", true, false, &store.log.Debug)
	cfg.Bool("io_debug", true, false, &ioDebug)

	modconfig.Module[moduleimapsql2.DB](cfg, "db", false, len(inlineArgs) == 0,
		"storage.db", nil, &db)
	modconfig.Module[moduleimapsql2.BlobStore](cfg, "blob", false, true,
		"storage.blob", nil, &blobStore)
	modconfig.Module[moduleimapsql2.BlobStore](cfg, "temp", false, false,
		"storage.blob", nil, &tempStore)
	modconfig.Module[moduleimapsql2.Locker](cfg, "lock", false, false,
		"storage.locker", nil, &locker)

	cfg.Section("quota", func(sect *config.Map) {
		config.DataSizeTyped(sect, "max_message_size", false, false,
			storeCfg.DefaultQuotas.MaxMessageSize, &storeCfg.DefaultQuotas.MaxMessageSize)
		sect.UInt32("max_message_count", false, false,
			storeCfg.DefaultQuotas.MaxMessagesCount, &storeCfg.DefaultQuotas.MaxMessagesCount)
		config.DataSizeTyped(sect, "max_storage_bytes", false, false,
			storeCfg.DefaultQuotas.MaxStorageBytes, &storeCfg.DefaultQuotas.MaxStorageBytes)
	})
	config.EnumMapped[maddystorage.CompressionAlgorithm](cfg, "compress", false, false,
		map[string]maddystorage.CompressionAlgorithm{
			"none": "",
			"zstd": maddystorage.CompressZSTD,
			"lzw":  maddystorage.CompressLZW,
		}, "", &storeCfg.Compress.Algorithm)
	cfg.Section("deduplicate", func(sect *config.Map) {
		storeCfg.Deduplicate.Enabled = true
		sect.Bool("attachments_only", false,
			storeCfg.Deduplicate.AttachmentsOnly, &storeCfg.Deduplicate.AttachmentsOnly)
		sect.DataSize("min_size", false, false,
			storeCfg.Deduplicate.MinSize, &storeCfg.Deduplicate.MinSize)
		sect.Enum("hash", false, false,
			[]string{"blake2b", "sha256", "sha512"},
			storeCfg.Deduplicate.Hash, &storeCfg.Deduplicate.Hash)
		sect.String("pepper", false, false,
			storeCfg.Deduplicate.HashPepper, &storeCfg.Deduplicate.HashPepper)
	})

	cfg.Bool("auto_create_accounts", false, true, &store.autoCreateAcct)

	modconfig.Group(cfg, "imap_filter", "imap_filters", &store.filters)

	cfg.Custom("delivery_map", false, false,
		func() (any, error) {
			return nil, nil
		},
		modconfig.TableDirective, &store.deliveryMap)
	config.EnumMapped[authz.NormalizeFunc](cfg, "delivery_normalize", false, false,
		authz.NormalizeFuncs, authz.NormalizeAuto, &store.deliveryNormalize)
	if _, err := cfg.Process(); err != nil {
		return err
	}

	if db == nil {
		if len(inlineArgs) == 0 {
			return errors.New("missing 'db' configuration directive")
		}

		var err error
		db, err = modconfig.ModuleDirective[moduleimapsql2.DB]("storage.db", cfg, config.Node{
			Name: "",
			Args: inlineArgs,
		})
		if err != nil {
			return fmt.Errorf("db configuration error: %w", err)
		}
	}
	if tempStore == nil {
		var err error
		tempStore, err = modconfig.ModuleDirective[moduleimapsql2.BlobStore]("storage.blob", cfg, config.Node{
			Name: "",
			Args: []string{"fs", filepath.Join(config.RuntimeDirectory, "buffer")},
		})
		if err != nil {
			return fmt.Errorf("temp blob configuration error: %w", err)
		}
	}

	if store.deliveryMap != nil {
		deliveryFunc := store.deliveryNormalize
		store.deliveryNormalize = func(email string) (string, error) {
			email, err := deliveryFunc(email)
			if err != nil {
				return "", err
			}
			mapped, ok, err := store.deliveryMap.Lookup(context.TODO(), email)
			if err != nil || !ok {
				return "", userDoesNotExist(err)
			}
			return mapped, nil
		}
	}

	storeComps.DB = db.GetDB()
	storeComps.MessageBlobStore = blobStore.GetBlobStore()
	storeComps.TempBlobStore = tempStore.GetBlobStore()
	if locker != nil {
		storeComps.Locker = locker.GetLocker()
	}

	var err error
	store.store, err = maddystorage.New(storeComps, storeCfg)
	if err != nil {
		return err
	}

	store.imap = store.store.IMAP(store.log.Zap(), imap2.Config{
		IODump:             ioDebug,
		AutoCreateAccounts: store.autoCreateAcct,
	})
	store.imapOpts = store.imap.Options()
	store.delivery = store.store.Delivery(delivery.Config{}, store.log.Zap())
	store.manage = store.store.Manager()

	return nil
}

func (store *Storage) Stop() error {
	return nil
}

type blobStoreAdapter struct {
	blobStore module.BlobStore
}

func (bs blobStoreAdapter) Create(ctx context.Context, path string) (io.WriteCloser, error) {
	b, err := bs.blobStore.Create(ctx, path, module.UnknownBlobSize)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func (bs blobStoreAdapter) Open(ctx context.Context, path string) (io.ReadCloser, error) {
	return bs.blobStore.Open(ctx, path)
}

func (bs blobStoreAdapter) Delete(ctx context.Context, path string) error {
	return bs.blobStore.Delete(ctx, []string{path})
}

func init() {
	modules.Register(modName, New)
}
