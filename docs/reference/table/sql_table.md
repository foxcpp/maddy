# SQL table mapping

The table.sql_table module implements table interface using a key and a value
column of a table in a SQL database.

It is a wrapper for [table.sql_query](sql_query.md) that generates the queries.
Use table.sql_query directly if you need custom ones.

Definition:

```
table.sql_table {
	driver <driver name>
	dsn <data source name>
	table_name <table name>

	# Optional:
	key_column <column name>
	value_column <column name>
}
```

Usage example:

```
# Store credentials in a SQLite3 DB.
auth.pass_table local_authdb {
	table sql_table {
		driver sqlite3
		dsn credentials.db
		table_name passwords
	}
}
```

The database table is created on start if it does not exist. If you use an
existing table, its key column should have a UNIQUE or PRIMARY KEY constraint.
Without it, changing the value of a key adds another row instead of replacing
the existing one.

table.sql_table is always "mutable" and can be used in contexts that require
writable key-value store, such as `maddy creds`.

## Configuration directives

### driver _driver name_
**Required.**

Driver to use to access the database. See [table.sql_query](sql_query.md) for
the list of supported drivers.

---

### dsn _data source name_
**Required.**

Data Source Name to pass to the driver. See [table.sql_query](sql_query.md) for
the format.

---

### table_name _name_
**Required.**

Name of the database table to use.

---

### key_column _name_
Default: `key`

Name of the column that contains lookup keys.

---

### value_column _name_
Default: `value`

Name of the column that contains lookup results.
