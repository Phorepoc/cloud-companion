# Choose a database

Cloud Companion stores its own data (devices, pairing codes, passkeys, connected accounts and text messages) in one
database. By default, it uses a SQLite file in the data volume, `/data/phecloud.db`, which needs no setup. For larger
installations, you can use PostgreSQL, MariaDB or MySQL instead.

## Select the database

Set `PHECLOUD_DB` to one of the following values:

| `PHECLOUD_DB` | Database |
|---|---|
| `/data/phecloud.db` (default), or any file path | SQLite |
| `postgres://user:password@host:5432/dbname?sslmode=disable` | PostgreSQL 13 or later |
| `mysql://user:password@host:3306/dbname` (or `mariadb://`) | MariaDB 10.6 or later, or MySQL 8 |

Before you start Cloud Companion, create the database and its user. Cloud Companion creates its own tables. Use the
`utf8mb4` character set. On MariaDB and MySQL, use the case-sensitive `utf8mb4_bin` collation, because IDs and codes are
case-sensitive.

At startup, Cloud Companion waits up to one minute for the database, so the database container can start at the same
time.

## Run the database with Docker Compose

`docker-compose.db.yml` adds a PostgreSQL or MariaDB container (`phe-postgres` or `phe-mariadb`). The container is
reachable only inside the Compose network and stores its data in its own volume.

1. Set a database password:

   ```
   export PHECLOUD_DB_PASSWORD=<a long random password>
   ```
2. Start Cloud Companion with PostgreSQL:

   ```
   export PHECLOUD_DB='postgres://phecloud:'$PHECLOUD_DB_PASSWORD'@postgres:5432/phecloud?sslmode=disable'
   docker compose -f docker-compose.yml -f docker-compose.db.yml --profile db-postgres up -d
   ```

   Or with MariaDB:

   ```
   export PHECLOUD_DB='mysql://phecloud:'$PHECLOUD_DB_PASSWORD'@mariadb:3306/phecloud'
   docker compose -f docker-compose.yml -f docker-compose.db.yml --profile db-mariadb up -d
   ```

## Upgrade

Each version updates the database tables automatically when it starts. No action is required.

## Back up and restore

- **SQLite:** `phecloud hub backup <dir>` creates a consistent copy of the database, the certificate, the key file and
  the mail hub data. `phecloud hub restore` restores it. See [Back up and restore](hub.md#backup-and-restore).
- **PostgreSQL and MariaDB:** the same command saves everything except the database. Back up the database with its own
  tools and store the result with the rest of the backup:

  ```
  docker exec phe-postgres pg_dump -U phecloud -Fc phecloud > phecloud.pgdump
  # restore: pg_restore -U phecloud -d phecloud --clean phecloud.pgdump
  docker exec phe-mariadb mariadb-dump -uphecloud -p"$PHECLOUD_DB_PASSWORD" --single-transaction phecloud > phecloud.sql
  # restore: mariadb ... < phecloud.sql
  ```

- In all cases, keep `connectors.key` (stored next to the certificate in `/data`) with the database. It encrypts the
  passwords of your connected accounts, which cannot be read without it.

## Move from SQLite to another database

Cloud Companion does not copy data between databases. Set `PHECLOUD_DB` to the new database, then pair your devices
again. The SQLite file is not changed, so you can switch back at any time.
