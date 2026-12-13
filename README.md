<p align="center"><img src="web/public/logo.svg" alt="Marina logo" width="120"></p>

# Marina

**Scheduled, encrypted backups of Docker volumes and databases to any S3 bucket. Configured in one YAML file.**

Marina runs as a single container next to your other services. On a cron schedule it copies Docker volumes and dumps
databases, packs them as `tar` + `zstd`, optionally encrypts them with [age](https://age-encryption.org/), and streams
them to an S3-compatible bucket. Old snapshots are pruned by a daily/weekly/monthly retention policy. A small web UI
shows what ran and what failed, and `marinactl` restores snapshots from the bucket.

![Marina web UI: backup schedules](docs/images/dashboard.png)

## What it does, and what it doesn't

**Marina does**

- Back up **Docker volumes**, optionally stopping the containers using them for a consistent copy
- Dump **PostgreSQL, MySQL, MariaDB and MongoDB** containers, with the database type detected from the image
- Upload to **any S3-compatible bucket**: AWS, Hetzner, DigitalOcean Spaces, self-hosted gateways, ...
- **Encrypt** archives with a password before they leave the host (optional)
- Run **cron schedules**, **retention** (e.g. 7 daily, 4 weekly, 6 monthly) and **pre/post hooks** per backup instance
- **Restore** with `marinactl`, which verifies every file's checksum; archives can also be opened without Marina
- Show status and logs in a **web UI** and **REST API**, also across several servers (**mesh**)

**Marina doesn't**

- Back up arbitrary host directories, only Docker volumes and database containers
- Do incremental or deduplicated backups: every snapshot is a full archive per target
- Do point-in-time database recovery: database backups are logical dumps
- Restore into running volumes or databases for you: `marinactl` extracts files and dumps into a directory
- Create buckets, or talk to anything other than S3 without a [custom backend image](#custom-backup-backends)

## How it works

![Marina architecture](docs/images/architecture.svg)

1. At the scheduled time, the **backup manager** copies each volume through a short-lived helper container and dumps
   each database with `docker exec`, into a staging directory on the host.
2. Each target is packed, compressed, optionally encrypted and **streamed to the bucket**, together with a manifest
   that lists every file and its checksum. Then retention removes snapshots that are no longer needed.
3. The **web UI / REST API** reads job history and logs from a local SQLite database. With `peers:` configured,
   it also shows the backups of other Marina nodes.

Details: [Archive format](docs/archive-format.md) · [Architecture](docs/architecture-diagram.md)

## Quick start: try it in two minutes

The [quickstart example](examples/quickstart/) is self-contained: it starts Marina, a local S3 server, a PostgreSQL
database and a volume with some files. You only need Docker.

```bash
git clone https://github.com/polarfoxDev/marina.git
cd marina/examples/quickstart
docker compose up -d
```

Open <http://localhost:8080> and click **Run now**. A few seconds later the backup shows as *Success*, and you can see
its log. Then list and restore it:

```bash
docker exec marina-demo marinactl list demo
docker exec marina-demo marinactl restore demo latest --out /tmp/restore
docker exec marina-demo ls -R /tmp/restore
```

The whole setup is [one config file](examples/quickstart/config.yml):

```yaml
instances:
  - id: demo
    s3:
      endpoint: s3:9000           # host[:port], no scheme
      bucket: marina-backups      # must already exist
      accessKeyId: demo-access-key
      secretAccessKey: demo-secret-key
      useSSL: false
      forcePathStyle: true
    encryption:
      password: demo-password     # optional: omit to store archives unencrypted
    schedule: "*/5 * * * *"
    retention: "7d:4w:6m"         # 7 daily, 4 weekly, 6 monthly snapshots
    targets:
      - volume: marina-demo-app-data   # a Docker volume name
      - db: demo-postgres              # a database container name
```

Clean up with `docker compose down -v && rm -rf staging`.

## Using it for real

1. Write a `config.yml` like the one above, with your bucket and credentials, and list your volumes and database
   containers as targets. Use `${VAR}` to read secrets from the environment, and set
   `authPassword` to protect the web UI.
   [config.example.yml](config.example.yml) shows every option.
2. Add Marina to your `docker-compose.yml`:

   ```yaml
   services:
     marina:
       image: ghcr.io/polarfoxdev/marina:latest
       container_name: marina
       restart: unless-stopped
       stop_grace_period: 30s # lets running backups restart containers they stopped
       ports:
         - "8080:8080"
       environment: # secrets, referenced as ${VAR} in config.yml
         MARINA_AUTH_PASSWORD: "${MARINA_AUTH_PASSWORD}"
         S3_ACCESS_KEY_ID: "${S3_ACCESS_KEY_ID}"
         S3_SECRET_ACCESS_KEY: "${S3_SECRET_ACCESS_KEY}"
         MARINA_ENC_PASSWORD: "${MARINA_ENC_PASSWORD}"
       volumes:
         - /var/run/docker.sock:/var/run/docker.sock:ro
         - ./staging:/backup             # must be a host bind mount, see below
         - marina-data:/var/lib/marina   # job history and logs
         - ./config.yml:/config.yml:ro

   volumes:
     marina-data:
   ```

   [docker-compose.example.yml](docker-compose.example.yml) is a complete example.
3. `docker compose up -d`, then check the web UI or `docker compose logs -f marina`.

**Keep the encryption password somewhere other than this server.** Without it, encrypted backups can't be restored.

## Web UI

The dashboard lists every backup instance with its schedule, last result and targets, and lets you start a backup
immediately. Each job has a log view, filterable by target and level.

![Job details with logs](docs/images/job-details.png)

When `peers:` is configured, the **Mesh** tab shows every Marina node with its online status, version and backups:

![Mesh overview](docs/images/mesh.png)

See [Web interface](docs/web-interface.md) for authentication, mesh setup and the REST API.

## Configuration

Marina reads its configuration from `/config.yml` (override with the `CONFIG_FILE` environment variable). The file
defines:

1. **Backup instances**: an S3 destination (or custom image), schedule, retention, optional encryption and hooks
2. **Targets** of each instance: volumes and database containers
3. **Global defaults**, e.g. `stopAttached` and `timeout`
4. **Mesh peers** and the web UI password (`authPassword`), both optional

The config is validated strictly at startup: unknown keys (e.g. a misspelled option), invalid cron schedules or
retention strings, unsupported `dbKind` values and similar mistakes stop Marina with an error listing every problem,
instead of being ignored. Every instance needs a `schedule` and at least one target.

Referenced volumes and containers are checked at backup time; missing ones are skipped with a warning in the log.

A fuller example with hooks and global defaults:

```yaml
instances:
  - id: hetzner-s3
    s3:
      endpoint: fsn1.your-objectstorage.com
      bucket: marina-backups
      accessKeyId: ${S3_ACCESS_KEY_ID}
      secretAccessKey: ${S3_SECRET_ACCESS_KEY}
    encryption:
      password: ${MARINA_ENC_PASSWORD}
    schedule: "0 2 * * *"   # daily at 2 AM
    retention: "7d:4w:6m"
    timeout: "10m"          # optional, default 60m
    targets:
      - volume: app-data
        paths: ["/"]
        stopAttached: true
      - db: postgres
        dumpArgs: ["--clean", "--if-exists"]
    beforeBackup:            # optional, runs inside an existing container
      - container: postgres
        command: "psql -U postgres -c 'CHECKPOINT;'"
    afterBackup:             # optional, runs in a temporary container
      - image: curlimages/curl:latest
        command: "curl -fsS -X POST https://my.app/backup-complete"

stopAttached: false            # global default for volume targets
timeout: "60m"                 # global default backup timeout
nodeName: ${NODE_NAME}         # defaults to the hostname
authPassword: ${MARINA_AUTH_PASSWORD}
peers:                         # optional mesh
  - http://marina-node2:8080
```

### Targets

#### Volume targets

| Field          | Required | Description                                  | Example          |
| -------------- | -------- | -------------------------------------------- | ---------------- |
| `volume`       | Yes      | Volume name (as shown in `docker volume ls`) | `"app-data"`     |
| `paths`        | No       | Paths to backup (relative to volume root)    | `["/", "/data"]` |
| `stopAttached` | No       | Stop attached containers during backup       | `true`           |

#### Database targets

| Field      | Required | Description                                   | Example                                                    |
| ---------- | -------- | --------------------------------------------- | ---------------------------------------------------------- |
| `db`       | Yes      | Container name (as shown in `docker ps`)      | `"postgres"`, `"my-mysql"`                                 |
| `dbKind`   | No*      | Database type (auto-detected if not provided) | `"postgres"`, `"mysql"`, `"mariadb"`, `"mongo"`            |
| `dumpArgs` | No       | Additional arguments for dump command         | `["--clean", "--if-exists"]` (PostgreSQL)                  |

**\*dbKind auto-detection**: Marina automatically detects the database type from the container image name (e.g., `postgres:16` → `postgres`).
You can override this by explicitly specifying `dbKind`. If detection fails and no `dbKind` is provided, the target will be skipped.

**Important for MySQL/MariaDB**: Pass credentials via `dumpArgs` using `["-uroot", "-pPASSWORD"]` format. Do not set `MYSQL_PWD`
environment variable as it interferes with container initialization.

> **Note**: Marina automatically generates a single tag for each backup in the format `type:name` (e.g., `volume:mydata` for volume backups
> or `db:postgres` for database backups).

### Staging directory mount

Marina requires `/backup` to be mounted as a **host bind mount** (not a Docker volume). This directory is used for:

- **Volume backups**: Staging data from Docker volumes before sending to backup destination
- **Database dumps**: Temporarily storing database dumps before backup
- **Custom backends**: Providing backup data to custom Docker image backends

Marina automatically detects the actual host path where `/backup` is mounted by inspecting its own container.
This host path is then used to create bind mounts in temporary containers for:

- Volume copy operations (temporary Alpine containers)
- Custom image backend containers (scoped to `/backup/{instanceID}`)

**Example mounting options**:

```yaml
volumes:
  - ./staging:/backup                # Relative path
  - /var/lib/marina/staging:/backup  # Absolute path
  - $HOME/marina-staging:/backup     # With environment variable
```

**Note**: Each custom backend container only sees its own instance's data at `/backup/{instanceID}` for security and isolation.

### Restoring a backup

Marina writes its own archive format directly to the bucket — see [Archive Format](docs/archive-format.md) for the exact layout. There is no
external backup tool involved, so restoring is done with `marinactl`, a small CLI built into the Marina image:

```bash
# List complete snapshots for an instance (decrypts manifests if a password is available)
docker exec marina marinactl list hetzner-s3

# Restore the latest snapshot
docker exec marina marinactl restore hetzner-s3 latest --out /tmp/restore

# Restore a specific snapshot, or just one target from it
docker exec marina marinactl restore hetzner-s3 20260823-020000 --out /tmp/restore --target volume:app-uploads
```

`marinactl` reads S3 credentials and the encryption password from the same config file Marina itself uses (`--config`, default `/config.yml`);
`--password` or `MARINA_ENC_PASSWORD` override the password for restoring on a machine without that config. Every restored file's checksum is
verified against the manifest as it streams, so a truncated or corrupted object is caught immediately rather than silently restored.

If encryption is enabled, an archive can also be recovered without Marina at all, using the standalone [`age`](https://github.com/FiloSottile/age)
CLI plus `zstd` and `tar`:

```bash
age -d -i key.txt backup.tar.zst.age | zstd -d | tar -x   # with an age identity file
age -d backup.tar.zst.age | zstd -d | tar -x              # with a password, interactively
```

### Custom backup backends

In addition to S3, Marina supports **custom Docker image backends** that allow you to implement your own backup logic. This is useful for:

- Backing up to a destination other than S3 (e.g. SFTP, another cloud provider)
- Implementing custom backup formats or compression
- Integrating with proprietary backup systems
- Custom data transformation before backup

**Configuration example**:

```yaml
instances:
  - id: custom-s3
    customImage: your-registry/your-backup-image:latest
    schedule: "0 3 * * *"
    env:
      BACKUP_ENDPOINT: https://backup.example.com
      BACKUP_TOKEN: ${BACKUP_TOKEN}
```

**How it works**:

1. Marina stages backup data in `/backup/{instanceID}` on the host
2. Marina creates a container from your custom image
3. Only that instance's subfolder is mounted at `/backup` in the container (scoped access)
4. Your container's `/backup.sh` script executes with access to the staged data
5. Marina captures the exit code (0 = success, non-zero = failure) and logs

**Your custom image must**:

- Have a `/backup.sh` script (or configure a different entrypoint)
- Read backup data from `/backup` directory
- Exit with code 0 on success, non-zero on failure
- Handle its own retention policy (Marina's retention config is informational only)

See the [custom backup image example](examples/custom-backup-image/) for a complete working example and
[custom backends documentation](docs/custom-backends.md) for detailed implementation guide.

## Documentation

- [Archive Format](docs/archive-format.md): object layout, manifest schema, and manual recovery without Marina
- [Custom Backends](docs/custom-backends.md): build your own backup backend as a Docker image
- [Architecture](docs/architecture-diagram.md): system design and data flow
- [Web Interface](docs/web-interface.md): dashboard, mesh mode and REST API
- [Logging](docs/logging.md): job logging and status tracking

## Requirements

- Docker 20.10 or later
- An S3-compatible bucket that already exists (or a custom backend image)

## Development

### Build from source

```bash
# Clone the repository
git clone https://github.com/polarfoxDev/marina.git
cd marina

# Build the binaries
go build -o marina ./cmd/manager
go build -o marina-api ./cmd/api
go build -o marinactl ./cmd/marinactl

# Or build the Docker image
docker build -t marina:dev .
```

### Run tests

```bash
go test ./...
```

The architecture diagram is written in [D2](https://d2lang.com) ([docs/diagrams/architecture.d2](docs/diagrams/architecture.d2)); the comment at the top of that file shows how to re-render it.

## License

Marina is licensed under the [MIT License](LICENSE).

## Contributing

Contributions are welcome! Please open an issue or pull request on GitHub.
