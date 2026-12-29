package storagectl

import (
	"fmt"
	"strconv"

	"github.com/foxcpp/maddy/framework/module/storage"
	"github.com/urfave/cli/v2"
)

func quotaInfo(be storage.ManagedStorage, ctx *cli.Context) error {
	username := ctx.Args().First()
	if username == "" {
		return cli.Exit("Error: USERNAME is required", 2)
	}

	usage, info, err := be.GetQuotaInfo(ctx.Context, username)
	if err != nil {
		return err
	}

	maxMessagesCount := ""
	if info.MaxMessagesCount != nil {
		maxMessagesCount = strconv.FormatUint(uint64(*info.MaxMessagesCount), 10)
	} else {
		maxMessagesCount = "unlimited"
	}
	maxStorageBytes := ""
	if info.MaxStorageBytes != nil {
		maxStorageBytes = strconv.FormatUint(*info.MaxStorageBytes, 10)
	} else {
		maxStorageBytes = "unlimited"
	}
	messageSize := ""
	if info.MaxMessageSize != nil {
		messageSize = strconv.FormatUint(uint64(*info.MaxMessageSize), 10)
	} else {
		messageSize = "unlimited"
	}

	fmt.Printf("messages_count\t%d/%s\n", usage.MessagesCount, maxMessagesCount)
	fmt.Printf("storage_bytes\t%d/%s\n", usage.StorageBytes, maxStorageBytes)
	fmt.Printf("message_size\t-/%s\n", messageSize)

	return nil
}

func setMaxMessagesCount(be storage.ManagedStorage, ctx *cli.Context) error {
	username := ctx.Args().First()
	if username == "" {
		return cli.Exit("Error: USERNAME is required", 2)
	}

	limit := ctx.Args().Get(1)
	if limit == "" {
		return cli.Exit("Error: LIMIT is required", 2)
	}

	var value *uint32
	if limit == "unlimited" {
		value = nil
	} else {
		limitNum, err := strconv.ParseUint(limit, 10, 32)
		if err != nil {
			return cli.Exit("Error: LIMIT must be an integer", 2)
		}
		limitNum32 := uint32(limitNum)
		value = &limitNum32
	}

	return be.SetAccountMaxMessages(ctx.Context, username, value)
}

func quotaMaxStorageBytes(be storage.ManagedStorage, ctx *cli.Context) error {
	username := ctx.Args().First()
	if username == "" {
		return cli.Exit("Error: USERNAME is required", 2)
	}

	limit := ctx.Args().Get(1)
	if limit == "" {
		return cli.Exit("Error: LIMIT is required", 2)
	}

	var value *uint64
	if limit == "unlimited" {
		value = nil
	} else {
		limitNum, err := strconv.ParseUint(limit, 10, 64)
		if err != nil {
			return cli.Exit("Error: LIMIT must be an integer", 2)
		}
		value = &limitNum
	}

	return be.SetAccountMaxStorageBytes(ctx.Context, username, value)
}
