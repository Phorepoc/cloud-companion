# Choosing the database

Cloud Companion keeps its own data (devices, pairing codes, passkeys, connected accounts, text messages) in one database.
By default that's a **SQLite file** in the data volume, `/data/phecloud.db`: nothing to run, nothing to set up. For a bigger
setup you can use **PostgreSQL** or **MariaDB / MySQL** instead.

`PHECLOUD_DB` picks the database:

| `PHECLOUD_DB` | database |
|---|---|
| `/data/phecloud.db` (default), or any file path | SQLite |
| `postgres://user:password@host:5432/dbname?sslmode=disable` | PostgreSQL 13 or newer |
| `mysql://user:password@host:3306/dbname` (or `mariadb://`) | MariaDB 10.6 or newer, or MySQL 8 |

Create the database and its user first; Cloud Companion creates its own tables. Use the `utf8mb4` character set. On
MariaDB or MySQL, pick the case-sensitive `utf8mb4_bin` collation, because ids and codes are case-sensitive.

Cloud Companion waits up to a minute for the database at start-up, so a database container that starts at the same time
is fine.

## With Docker Compose

`docker-compose.db.yml` adds a PostgreSQL or MariaDB container (`phe-postgres` or `phe-mariadb`). It is reachable only
inside the compose network and keeps its data in its own volume.

```
export PHECLOUD_DB_PASSWORD=<a long random password>
# PostgreSQL
export PHECLOUD_DB='postgres://phecloud:'$PHECLOUD_DB_PASSWORD'@postgres:5432/phecloud?sslmode=disable'
docker compose -f docker-compose.yml -f docker-compose.db.yml --profile db-postgres up -d
# or MariaDB
export PHECLOUD_DB='mysql://phecloud:'$PHECLOUD_DB_PASSWORD'@mariadb:3306/phecloud'
docker compose -f docker-compose.yml -f docker-compose.db.yml --profile db-mariadb up -d
```

## Upgrades

Each new version updates the database's tables by itself when it starts. There is nothing to run.

## Backup and restore

- **SQLite:** `phecloud hub backup <dir>` makes a safe copy of the database, the certificate, the key file and the mail
  hub's data. `phecloud hub restore` puts it back. See [hub.md](hub.md#backup-and-restore).
- **PostgreSQL / MariaDB:** the same command saves everything **except** the database. Back that up with the database's
  own tools and keep it with the rest:

  ```
  docker exec phe-postgres pg_dump -U phecloud -Fc phecloud > phecloud.pgdump
  # restore: pg_restore -U phecloud -d phecloud --clean phecloud.pgdump
  docker exec phe-mariadb mariadb-dump -uphecloud -p"$PHECLOUD_DB_PASSWORD" --single-transaction phecloud > phecloud.sql
  # restore: mariadb ... < phecloud.sql
  ```

- Either way, keep `connectors.key` (next to the certificate in `/data`) with the database. The passwords of your connected
  accounts are locked with it, and can't be read without it.

## Moving from SQLite to another database

There's no automatic copy. Set `PHECLOUD_DB` to the new database and pair your devices again. Your SQLite file stays
untouched until then, so you can switch back.
