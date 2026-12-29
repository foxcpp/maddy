# imapsql storage (version 2)

The storage.imapsql2 module implements IMAP index and message metadata storage
using a SQL relational database and stores message part bodies in blob storage.

It is the storage backend for the IMAP4rev2 endpoint.

Supported DB backends:

- SQLite (native C `libsqlite3` via `mattn/go-sqlite3`, or pure-Go transpiled
  `modernc.org/sqlite3`)
- PostgreSQL 16 or newer

Messages are parsed into a MIME part tree; part bodies are stored in the
configured blob store. Attachments can optionally be deduplicated and part
bodies can be compressed. Multipart epilogues longer than 1 KiB are truncated.
Per-account quotas can limit message count, and total storage
usage.

Deduplication requires a working Unix `flock` implementation on a filesystem
shared by all processes using the same blob store. On filesystems with broken
`flock` (including many network filesystems), enabling deduplication will
eventually cause data loss. See "Blob locker configuration" below before
enabling it.

storage.imapsql2 also can be used as a lookup table. It returns empty string
values for existing usernames. This might be useful with `destination_in`
directive e.g. to implement catch-all addresses (this is a bad idea to do so,
this is just an example):
```
destination_in &local_mailboxes {
	deliver_to &local_mailboxes
}
destination example.org {
	modify {
		replace_rcpt regexp ".*" "catchall@example.org"
	}
	deliver_to &local_mailboxes
}
```

## Configuration directives

```
storage.imapsql2 local_mailboxes {
    db sqlite imapsql.db
    blob fs messages
    temp fs buffer
    lock flock messages.locks
    auto_create_accounts true
    debug no
    io_debug no
    compress zstd
    quota {
        max_message_size 100M
        max_message_count 100K
        max_storage_bytes 10G
    }
    deduplicate {
        attachments_only true
        min_size 16K
        hash blake2b
        pepper MADDY-STORAGE
    }
    imap_filter {
        command /etc/maddy/sieve.sh {account_name}
    }
    delivery_map identity
    delivery_normalize auto
}
```

Relative paths in sub-module arguments are resolved relative to `state_dir`.

### db _module_ [_args...]_
**Required.**<br>
Default: not specified

Database backend module. Implementations are described below in "DB configuration".

### blob _module_ [_args...]_
**Required.**<br>
Default: not specified

Persistent blob store module for message part bodies. Implementations are
described below in "Blob storage configuration".

### temp _module_ [_args...]_
**Required.**<br>
Default: not specified

Temporary blob store module used for staging incoming message data and for
copying deduplicated blobs when the persistent store does not support atomic
rename. Implementations are described in "Blob storage configuration".

### lock _module_ [_args...]_
Default: automatic sibling directory `<absolute blob path>.locks` for the
filesystem blob store

Blob locker module. Implementations are described in "Blob locker
configuration". Omitting this directive uses the filesystem locker with a
`.locks` directory next to the persistent filesystem blob directory.

### auto_create_accounts _boolean_
Default: `true`

If enabled, storage accounts are automatically created when first accessed
via IMAP with successful authentication.

---

### debug _boolean_
Default: global directive value

Enable verbose logging.

---

### io_debug _boolean_
Default: `no`

Enable verbose IMAP protocol I/O logging.

---

### compress _algorithm_
Default: `none`

Compress newly stored message part bodies. Supported algorithms:

- `none` — no compression
- `zstd` — Zstandard compression
- `lzw` — LZW compression

Compression settings are persistent per stored part: previously compressed
messages stay compressed and remain readable if `compress` is changed, and the
setting only affects newly stored part bodies.

---

### quota { ... }
Default: not set (uses defaults below)

Per-account quota limits. Limits are enforced on SMTP delivery, IMAP APPEND,
and IMAP COPY. Exceeding the message size limit is a permanent failure;
exceeding the message count or storage limit is temporary and can succeed after
space is freed. Rejected writes are atomic and leave no stored message or blob
usage behind.

Quota usage is logical and counts folder entries. A COPY
consumes additional count and storage for its new entry, and a deduplicated
blob is still counted for every message that references it. Marking a message
`\Deleted` does not release usage; EXPUNGE or mailbox deletion does.

Quotas are exposed to IMAP clients through QUOTA extension (RFC 9208) using
one quota root per account named after the account. The `MESSAGE` resource
reports message count and `STORAGE` reports total size in 1024-octet units
(rounded up). Resources with a zero limit are omitted; an account with no
limits has no quota root. The message size limit is advertised through
APPENDLIMIT (RFC 7889)..

These directives set the default limits for accounts without per-account
overrides. A zero value means unlimited.

#### max_message_size _size_
Default: `100M`

Maximum size of a single message. Applies to SMTP delivery, IMAP APPEND, and
IMAP COPY, and is advertised through APPENDLIMIT. `0` disables the limit.

#### max_message_count _number_
Default: `0` (unlimited)

Maximum number of messages in an account.

#### max_storage_bytes _size_
Default: `0` (unlimited)

Maximum total storage usage for an account. `0` disables the limit.

---

### deduplicate { ... }
Default: not set (deduplication disabled)

Presence of this section enables content-addressed deduplication of eligible
message part blobs. Identical parts then share one blob under the `dedup/`
blob namespace.

**Warning:** deduplication requires a reliable cross-process `flock`
implementation and the same lock directory for every writer, reclaimer, and
maintenance tool sharing the blob store. A broken or unsupported `flock` will
eventually cause data loss. Read "Blob locker configuration" before enabling
this section.

Deduplication applies to parts whose stored size (after compression, if
enabled) is at least `min_size` and, when `attachments_only` is true, that have
a `Content-Disposition: attachment` header. Changing `hash` or `pepper` changes
the names of newly stored blobs: existing blobs remain readable by existing
messages but are not reused for new deduplication.

#### attachments_only _boolean_
Default: `true`

Only deduplicate MIME parts with `Content-Disposition: attachment`. If false,
deduplication is applied to all external parts.

#### min_size _size_
Default: `16K`

Minimum part size eligible for deduplication. Parts smaller than this are
stored under their unique names. `0` admits all eligible external parts.

#### hash _name_
Default: `blake2b`

Hash algorithm used to derive shared blob names. Supported values: `blake2b`,
`sha256`, `sha512`.

#### pepper _string_
Default: `MADDY-STORAGE`

Value prepended to part content before hashing. Changing it causes new blobs
to be stored under different names; existing blobs remain readable by existing
messages but are not reused for new deduplication.

---

### imap_filter { ... }
Default: not set

Specifies IMAP filters to apply for messages delivered from the SMTP pipeline.
Quarantined messages bypass IMAP filters and are delivered to Junk.

Example:
```
imap_filter {
	command /etc/maddy/sieve.sh {account_name}
}
```

---

### delivery_map _table_
Default: not set (use normalized address directly)

Use the specified table module to map recipient addresses from incoming
messages to mailbox names. Normalization specified by `delivery_normalize` is
applied before `delivery_map`. If lookup fails or returns no result, the
recipient is rejected with SMTP `501 5.1.1 User does not exist`.

---

### delivery_normalize _name_
Default: `auto`

Normalization function applied to recipient addresses before `delivery_map` or
mailbox lookup.

Available options:

- `auto`                    PRECIS fold for valid email addresses, otherwise PRECIS UsernameCaseMapped
- `precis_casefold_email`   PRECIS UsernameCaseMapped profile + U-labels form for domain
- `precis_casefold`         PRECIS UsernameCaseMapped profile for the entire string
- `precis_email`            PRECIS UsernameCasePreserved profile + U-labels form for domain
- `precis`                  PRECIS UsernameCasePreserved profile for the entire string
- `casefold`                Convert to lower case
- `noop`                    Nothing

## DB configuration

### SQLite (`storage.db.sqlite`)

Store message metadata in a SQLite database file. Both native C SQLite
(`mattn/go-sqlite3` / `libsqlite3`, used on cgo builds by default) and the
transpiled pure-Go `modernc.org/sqlite3` implementation are supported; the
latter is selected when building with the `modernc` build tag or without CGo support.

```
storage.imapsql2 local_mailboxes {
    db sqlite imapsql.db

    ...
}
```

`db sqlite` takes one argument: path to the SQLite database file. Relative
paths are interpreted relative to `state_dir`.

#### slow_log_threshold _duration_
Default: `1s`

Queries that take longer than this are logged at info level.

#### migrate_on_open _boolean_
Default: `true`

Run database schema migrations when the storage is opened.

#### disable_optimize_on_open _boolean_
Default: `false`

Skip the `PRAGMA optimize` run performed once after opening/migrating the
database.

#### optimize_period _duration_
Default: `6h`

Interval between periodic background `PRAGMA optimize` runs.

#### no_periodic_optimize _boolean_
Default: `false`

Disable the background periodic `PRAGMA optimize` goroutine. The open-time
optimize still runs unless `disable_optimize_on_open` is set.

#### mmap_size _size_
Default: `4G`

Memory-mapped I/O window requested from SQLite. SQLite clamps this to its
compile-time maximum.

#### cache_size _size_
Default: `4G`

Per-connection SQLite page cache size. Note that this is allocated per open
connection; raising it increases worst-case memory use alongside
`max_connections`.

#### max_connections _integer_
Default: `0` (library default 32)

Maximum number of open database connections. Zero or negative uses the
library default of 32 connections for SQLite.

### PostgreSQL (`storage.db.postgresql`)

Store metadata in PostgreSQL.

```
storage.imapsql2 local_mailboxes {
    db postgresql postgres://maddy@localhost/maddy?sslmode=disable

    blob fs messages/
    temp fs buffer/
}
```

`db postgresql` takes one argument: the PostgreSQL connection string (DSN).
The server is pinged when the storage is opened.

If the connection DSN is not provided via arguments, it should be provided
via `dsn` directive.

```
storage.imapsql2 local_mailboxes {
    db postgresql {
        dsn postgres://maddy@localhost/maddy?sslmode=disable
    }
    ...
}

# or

storage.db.postgresql shared_db {
    dsn postgres://maddy@localhost/maddy?sslmode=disable
}

storage.imapsql2 local_mailboxes2 {
    db &shared_db
    ...
}
```

#### slow_log_threshold _duration_
Default: `1s`

Queries that take longer than this are logged at info level.

#### migrate_on_open _boolean_
Default: `true`

Run database schema migrations when the storage is opened.

#### max_connections _integer_
Default: `0` (unlimited)

Maximum number of open database connections; zero or negative leaves the
database/sql pool unbounded. Set this to a value below the PostgreSQL server's
`max_connections` budget shared by all maddy processes.

Sharing DB instance means sharing connection pool. If you define DB separately:
```
storage.db.postgresql message_db {
    dsn postgres://maddy@localhost/maddy?sslmode=disable
}

storage.imapsql2 local_mailboxes {
    db &message_db
    ...

    locker postgresql {
      db &message_db
    }
}
```
Then `max_connections` applies to all .

## Blob storage configuration

`storage.blob` modules can be used as a blob storage. E.g. to store messages
and temporary files in FS directories, use `storage.blob.fs`:
```
storage.imapsql2 local_mailboxes {
    ...

    blob fs messages
    temp fs buffer
}
```

The argument is the path to an existing directory (relative paths are resolved
from `state_dir`). Blobs are published atomically via temporary
files and hard links, and existing blobs are never overwritten.

Use separate directories for the persistent `blob` store and the `temp`
staging store. There are no additional configuration directives. All processes
and maintenance tools using the same blob directory must use the same lock
directory; see "Blob locker configuration".

## Blob locker configuration

### Unix flock (`storage.locker.flock`)

Use advisory Unix `flock` locks stored in a directory shared by all maddy
processes and tools accessing the same blob store.

This is the default locker implementation used for filesystem-based blob storage.

**Warning:** Locking is required for safe blob reclamation and especially for
deduplication. Every writer and reclaimer sharing the blob store — including
delivery processes and maintenance tools — must use a lock-aware configuration
and the same underlying lock directory. Unreliable `flock` on network filesystems and
cross-host sharing are unsupported; a broken `flock` will eventually cause
data loss.

The lock directory should be dedicated, outside the blob store namespace, and
not writable by untrusted users. Aliases, symlinks, containers, and mount
namespaces must resolve to the exact same underlying directory for all
participants. Missing directories are created with mode `0700` and lock files
with mode `0600`; existing permissions are not changed. Separate Unix users
need shared-group permissions prepared beforehand or must run as the same user.
Lock files persist per blob name: monitor the lock directory's disk and inode
usage, and never unlink lock files while any participating process may hold or
wait for a lock.

Locker is unavailable on platforms without the supported Unix `flock`
implementation.

```
storage.imapsql2 local_mailboxes {
    db sqlite imapsql.db

    blob fs messages
    temp fs buffer
    lock flock messages.locks
}
```

The argument is the lock directory path (relative paths are resolved from
`state_dir`). If `lock` is omitted, the filesystem blob store uses the sibling
directory `<absolute blob directory>.locks` automatically.

### PostgreSQL (`storage.locker.postgresql`)

Use PostgreSQL metadata database for blob locking. The database is provided via `db`
subdirective and should be the same DB as one that provides metadata storage.

This is the default locker implementation used for non-filesystem-based blob storage
if the DB is also PostgreSQL.

If used inline, database DSN can be provided via arguments, locker will intialize new
DB connection internally. Example:
```
storage.imapsql2 local_mailboxes {
    db postgresql ...

    blob fs messages
    temp fs buffer
    lock postgresql same_dsn_as_db
}
```

Otherwise, a DB instance should be provided via `db` directive, example:
```
storage.locker.postgresql blob_locker {
    db postgresql same_dsn_as_db
}
storage.imapsql2 local_mailboxes {
    db postgresql same_dsn_as_db

    blob fs messages
    temp fs buffer
    lock &blob_locker
}
```
