# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.0.0] - 2026-12-13

First stable release. From here on Marina follows semantic versioning strictly.

### Added

- `next` Docker image, built from `develop` after its tests pass, for trying unreleased changes. It shows its version as e.g. `1.0.0-next.3f2a9c1`; no git tag or GitHub release is created
- Marina logo, shown in the README, the web UI header, the login page and as favicon
- Self-contained quickstart example (`examples/quickstart`): Marina, a local S3 server, a database and a volume, started with one `docker compose up`
- README: overview of what Marina does and doesn't do, an architecture diagram (D2 source in `docs/diagrams`) and screenshots of the web UI
- "Mesh" tab in the web UI, shown when `peers:` are configured: every node with its online status,
  Marina version (highlighted if it differs from this node's) and its backup instances with their
  targets and latest status. Backed by the new `GET /api/mesh` endpoint, which queries the peers
  live; `GET /api/info` now also returns `peerCount`
- The web UI header shows the Marina version. `web/package.json` now carries the app version
  (it was a fixed `1.0.0`) and must be bumped together with `VERSION`; a unit test enforces this

### Changed

- **Breaking**: The config is now validated strictly at startup, and all problems are reported at
  once. Configs that used to load may now be rejected:
  - Unknown keys are an error (previously a misspelled option such as `stopattached` was silently
    ignored)
  - `schedule` must be a valid five-field cron expression and is required; instances without a
    schedule used to be skipped silently
  - Every instance needs at least one target (previously skipped silently)
  - `retention` must be `daily:weekly:monthly` with matching units (e.g. `7d:4w:6m`, `10:5:1`).
    Anything else, including `0:0:0`, used to fall back to the default policy without a warning
  - Instance ids, volume names and container names may only contain letters, digits, `_`, `.`
    and `-`; volume `paths` must not contain `..`
  - `dbKind` must be one of `postgres`, `mysql`, `mariadb`, `mongo`; `paths`/`stopAttached` are
    rejected on db targets and `dbKind`/`dumpArgs` on volume targets
  - An `encryption` block with an empty password is an error (e.g. an unset environment
    variable); previously the archives were then silently stored unencrypted
  - `s3.endpoint` must not include a scheme or path; `env` is rejected on S3 instances
  - Hooks need exactly one of `container`/`image` and a `command`
  - Timeouts must be positive; `peers` must be `http(s)://host[:port]` URLs

### Removed

- MinIO is no longer used anywhere: the S3 backend tests now run against the Versity S3 Gateway
  (like the integration tests already did), and the docs and `config.example.yml` no longer name
  MinIO as an example S3 server. The `minio-go` client library is still used to talk to S3
- Redis is no longer listed as a supported database in the docs -- it never was: there is no
  Redis dump support, and such targets always failed with "unsupported db kind"

### Security

- `GET /api/logs/job/{id}?nodeUrl=` now only accepts peers listed in `peers:` (400 otherwise).
  Previously any URL was accepted, and fetching from it logged in there with the auth password,
  so a crafted link opened by a logged-in user could send the password to an arbitrary host
- The API server now exits if the config can't be loaded, instead of continuing with an empty
  config -- which silently disabled authentication

### Fixed

- Commands run inside containers (database dumps, volume copies, `beforeBackup`/`afterBackup`
  hooks with `container:`) now fail when they exit non-zero. Previously the exit code was ignored:
  a failed hook counted as successful, and a dump or copy that failed part-way was backed up as if
  complete as long as it had produced any data
- Volume copies taking longer than five minutes were cut off (the helper container exited after
  `sleep 300`, killing the copy) and, because of the above, uploaded truncated without an error
- Volume paths with spaces or quotes no longer break the copy command
- Command output in logs no longer contains Docker stream framing bytes
- The S3 backend tests no longer skip silently when their test server can't be started (with
  MinIO's images no longer pullable, they were being skipped in CI); they now only skip when no
  docker daemon is reachable
- Hooks with `image:` no longer intermittently fail with "no such container" after succeeding
- On `docker stop`, the manager now cancels running backups and restarts any containers they
  stopped (`stopAttached`) before exiting. Previously it was killed mid-backup and those containers
  stayed stopped. Containers are also restarted when a backup times out. The compose examples now
  set `stop_grace_period: 30s`

## [0.14.0] - 2026-12-13

### Changed

- **Backend**: Updated Go from 1.26.0 to 1.27.0 (`go.mod`, Dockerfile, CI)
- **Backend**: Updated all Go dependencies to latest versions (age 1.4.0, chi 5.5.0, minio-go 7.4.1,
  modernc sqlite 1.64.0, `golang.org/x/*`, OpenTelemetry, etc.)
- **Backend**: Migrated the Docker SDK from the frozen `github.com/docker/docker` (last release
  v28.5.2) to its successor modules `github.com/moby/moby/client` v0.6.4 and
  `github.com/moby/moby/api` v1.57.1. No behaviour change; API version negotiation is now the
  client's default
- **Frontend**: Updated React and React DOM to 19.3.1, Vite to 8.4.2, Tailwind CSS to 4.3.5,
  ESLint to 10.17.0, typescript-eslint to 8.75.0, wouter to 3.13.0 and all other web dependencies to
  latest versions
- **Frontend**: TypeScript still held at 6.0.3 rather than 7.0 -- `typescript-eslint` 8.75 still
  only supports `<6.1.0`
- **Docker**: Frontend build stage now uses `node:24-alpine` instead of `node:20-alpine` (Node 20 is
  end-of-life)

## [0.13.0] - 2026-12-13

### Added

- "Run now" button in the web UI (schedule cards and instance page) to start a backup immediately,
  outside the cron schedule; works for instances on mesh peers too
- `POST /api/schedules/{instanceID}/run` endpoint: returns 202 when queued, 404 for an unknown
  instance, 409 if a run is already queued or in progress. With `?nodeUrl=` the request is forwarded
  to that mesh peer (only peers listed in `peers:` are accepted)
- Schedules returned by `GET /api/schedules/` now include `nodeUrl` for instances on mesh peers

### Changed

- Manual runs are queued in a new `backup_triggers` table that the manager polls every 2 seconds
  (the API and manager are separate processes that only share the database), so a run starts a
  moment after the click rather than instantly
- A backup for an instance is now skipped, with a warning, if a backup for that instance is already
  running. This applies to scheduled runs too: previously, overlapping cron runs of the same
  instance ran concurrently
- Manual run requests still queued when the manager starts are dropped, so a click made while the
  manager was down doesn't cause an unexpected backup after a restart

## [0.12.0] - 2026-08-23

### Changed

- **Backend**: Updated Go from 1.25.5 to 1.26.0
- **Backend**: Updated all Go dependencies to latest versions
- **Frontend**: Updated to Vite 8, ESLint 10, Tailwind CSS 4.3, React 19.2.8, and all other web
  dependencies to latest versions
- **Frontend**: `packageManager` pin updated from pnpm 9.0.0 to 10.33.2 to match the version
  actually in use
- **Frontend**: TypeScript held at 6.0.3 rather than the newly-released 7.0 (the Go-ported
  compiler) since `typescript-eslint` doesn't support it yet
- **Frontend**: Two `eslint-plugin-react-hooks` v7 rules (`set-state-in-effect`, `immutability`)
  are disabled -- they flag the app's standard fetch-on-mount/poll effect pattern throughout the
  codebase rather than an actual issue

### Fixed

- Added the missing `vite-env.d.ts` type reference, required by the updated TypeScript version for
  CSS side-effect imports to type-check

## [0.11.0] - 2026-08-23

### Added

- Native S3 backend (`internal/backend/s3.go`): archives each target as tar+zstd and streams it
  directly to any S3-compatible bucket via the S3 API -- no third-party backup tool involved
- Optional end-to-end encryption of backup archives, password-based via [age](https://age-encryption.org/)
  (`encryption.password` in config; omit it to store archives unencrypted)
- `marinactl`, a CLI shipped in the Docker image for listing and restoring snapshots directly from
  S3 (`marinactl list`, `marinactl restore`) -- see [Archive Format](docs/archive-format.md)
- Config validation (`config.Validate`, called from `config.Load`): a destination that's neither S3
  nor a custom image (or is both), an incomplete `s3:` block, a malformed `timeout`, or a duplicate
  instance id now fails fast at config load with a clear error, instead of at runtime
- Retention is now enforced (and testable) directly by Marina (`helpers.SelectExpiredSnapshots`)
  rather than delegated to an external tool; retention failures are now logged instead of silently
  discarded
- Instance-level `beforeBackup` and `afterBackup` hooks for running commands before/after backups
- Hooks can execute in existing containers (`container:`) or temporary containers (`image:`)
- `ExecInTemporaryContainer` function for running hook commands in ephemeral containers

### Changed

- **Breaking**: `repository:` + freeform `env:` credentials replaced by a typed `s3:` block
  (`endpoint`, `bucket`, `accessKeyId`, `secretAccessKey`, ...); `env:` is now custom-image-backend
  only. See [config.example.yml](config.example.yml) for the new schema
- **Breaking**: `resticTimeout:` renamed to `timeout:` (instance and global)
- Moved hook system from per-target `preHook`/`postHook` to instance-level `beforeBackup`/`afterBackup`
- `afterBackup` hook failures log errors but don't fail successful backups
- Config env-var expansion (`${VAR}`/`$VAR`) now walks every field via reflection instead of a
  hand-maintained field list, fixing a bug where `beforeBackup`/`afterBackup` fields were never
  expanded

### Removed

- **Breaking**: Restic backend and the vendored `restic` binary. Existing restic repositories are
  **not** readable by this version -- restore any backups you need with the restic CLI (or keep a
  0.10.x container available) before upgrading, then reconfigure instances with the new `s3:` block
- **Breaking**: SFTP support (was restic-only; use a [custom image backend](docs/custom-backends.md)
  if you need it)
- Per-target `preHook` and `postHook` configuration options (replaced by instance-level hooks)

## [0.10.0] - 2026-01-04

### Changed

- **Frontend**: Migrated from React Router v6 to Wouter (~2KB vs ~17KB) for lighter bundle size
- **Frontend**: Updated to React 19
- **Frontend**: Updated all web dependencies to latest versions
- **Backend**: Updated Go version from 1.25.3 to 1.25.5
- **Backend**: Updated all Go dependencies to latest versions

### Fixed

- Fixed Vite build warning about mixed static/dynamic imports of api module

## [0.9.0] - 2025-11-30

### Added

- Documentation for SFTP backend setup with SSH key configuration
- OpenSSH client added to Docker image for SFTP backend support

## [0.8.0] - 2025-11-29

### Changed

- Custom backend log streaming: logs now stream in real-time during backup execution instead of only appearing after completion

### Fixed

- Custom backend staging directory cleanup: timestamp directories are now properly cleaned up after each backup run, preventing unlimited disk space growth

## [0.7.1] - 2025-11-19

### Changed

- Update restic to version 0.18.1

## [0.7.0] - 2025-11-19

### Changed

- **BREAKING**: Default config file path changed from `config.yml` to `/config.yml` for Docker-friendly defaults
  - Mount config to `/config.yml` in container: `- ./config.yml:/config.yml:ro`
  - Override with `CONFIG_FILE` env var if needed: `CONFIG_FILE=/app/config.yml`
  - See updated documentation in README for examples
- **BREAKING**: Moved `nodeName` and `authPassword` from `mesh` section to top-level config fields
  - `mesh.nodeName` → `nodeName` (top-level field)
  - `mesh.authPassword` → `authPassword` (top-level field)
  - The `mesh` section now only contains `peers` list for actual mesh networking
  - This makes single-node authentication and node naming more intuitive
  - Example single-node config: `nodeName: my-server` and `authPassword: secret` at top level
  - Example mesh config: Add `mesh: { peers: [...] }` in addition to the top-level fields
- **BREAKING**: Simplified peer federation configuration and removed nested `mesh` section
  - `mesh.peers` → `peers` (top-level field)
  - Removed `MeshConfig` struct entirely - just use top-level `peers` array
  - Terminology changed from "mesh mode" to "peer federation" for clarity
  - Internal package renamed from `internal/mesh` to `internal/peer`
  - Configuration is now flatter and more intuitive: `nodeName`, `authPassword`, and `peers` all at top level
  - Example: `peers: ["http://node2:8080", "http://node3:8080"]`

## [0.6.0] - 2025-11-19

### Changed

- **BREAKING**: Removed direct environment variable fallbacks for `NODE_NAME` and `MARINA_AUTH_PASSWORD`
  - These must now be configured in `config.yml` under `mesh.nodeName` and `mesh.authPassword`
  - Environment variable expansion still works (e.g., `nodeName: ${NODE_NAME}`)
  - Node name defaults to hostname if not specified in mesh config
  - Auth password has no default - leave empty to disable authentication
- **BREAKING**: Removed direct `CORS_ORIGINS` environment variable support
  - Use `corsOrigins` array in `config.yml` instead
  - Environment variable expansion works: `corsOrigins: [${CORS_ORIGIN_1}, ${CORS_ORIGIN_2}]`
- **BREAKING**: Removed direct `DB_PATH` environment variable support
  - Use `dbPath` field in `config.yml` instead (defaults to `/var/lib/marina/marina.db`)
  - Environment variable expansion works: `dbPath: ${DB_PATH}`
- **BREAKING**: Completely removed Docker label-based discovery system
  - All backup targets (volumes and databases) must now be defined in `config.yml` under the `targets` field of each instance
  - Removed support for `dev.polarfox.marina.*` Docker labels
  - Target validation now happens at backup time, not at startup
  - Volumes and containers are looked up by name during backup execution
  - Fails with clear error messages if configured volume/container doesn't exist
- **BREAKING**: Removed shorthand syntax for target configuration (e.g., `"volume:name"` and `"db:name"`)
  - Use proper YAML syntax instead: `volume: name` or `db: name`
  - This makes configuration clearer and removes unnecessary string parsing
- Configuration now fully supports environment variable expansion in all fields
  - All config fields support `${VAR}` or `$VAR` syntax
  - Includes new fields: `dbPath`, `apiPort`, `corsOrigins`
- Simplified architecture: no more periodic rediscovery or Docker event listening
  - Removed `internal/docker/discovery.go` and `internal/docker/events.go`
  - No more `DISCOVERY_INTERVAL` or `ENABLE_EVENTS` environment variables
  - Configuration changes require restart (edit config.yml and restart Marina)

### Added

- New `dbPath` field in config.yml for database path configuration
- New `apiPort` field in config.yml for API server port configuration
- New `corsOrigins` array in config.yml for additional CORS origins

### Removed

- **BREAKING**: Removed `internal/docker/discovery.go` - discovery system no longer needed
- **BREAKING**: Removed `internal/docker/events.go` - Docker event listener no longer needed
- **BREAKING**: Removed dynamic discovery and automatic rescheduling features

### Fixed

- Manager now respects `mesh.nodeName` from config.yml instead of always reading `NODE_NAME` environment variable directly (consistent with API server behavior)
- Fixed comment typo in manager: "resticresticTimeout" → "restic timeout"

## [0.5.0] - 2025-11-19

### Added

- File size validation: Backups now fail if ALL files are empty (0 bytes), preventing silent failures from database dumps or volume copies. Individual empty files are allowed (normal for lock files, .gitkeep, etc.) as long as at least one file has content

### Changed
- **BREAKING**: Removed `dev.polarfox.marina.tags` label - Marina now auto-generates a single tag for each backup
  - Volume backups: `volume:<name>`
  - Database backups: `db:<kind>`
- `dbKind` is now optional for database targets (auto-detected from container image if not specified)
- Web UI: Log level filter now defaults to INFO instead of "All Levels"
- Web UI: Log level filtering now works hierarchically (DEBUG shows all logs, INFO shows INFO+WARN+ERROR, WARN shows WARN+ERROR, ERROR shows only ERROR)

### Fixed

- Web UI now loads logs one final time after job completion to prevent missing final log entries when transitioning from "in_progress" to finished states

## [0.4.1] - 2025-11-16

### Fixed

- Fixed panic when Docker events contain IDs shorter than 12 characters (slice bounds out of range error)
- Web UI: "Next run" time now correctly displays future times (e.g., "in 5 minutes") instead of showing "Just now"

## [0.4.0] - 2025-11-16

### Added

- Custom Docker image backend support as an alternative to Restic
- `customImage` field in instance configuration to specify custom backup images
- Custom image backend containers only have access to their instance's subfolder (`/backup/{instanceID}` mounted to `/backup`)
- Backend interface to support multiple backup implementations
- Example custom backup image with random failure simulation (75% success rate)
- Environment variables `MARINA_INSTANCE_ID` and `MARINA_HOSTNAME` passed to custom images
- Documentation and README for creating custom backup images
- `resticTimeout` configuration option (global and per-instance) for backup operations with Go duration format (e.g., "5m", "30s", "1h")
- Restic automatically runs `unlock` before backups to clear stale locks from previous runs

### Changed

- **BREAKING**: Staging directory (`/backup`) now requires host bind mount instead of Docker named volume
- Marina now automatically detects the actual host path for `/backup` by inspecting its own container mounts
- Volume copy containers now use host bind mount for staging directory
- Removed automatic staging volume detection logic
- All docker-compose examples updated to use `./staging:/backup` bind mount
- Refactored backend to use interface-based design (Restic and Custom Image implementations)
- `repository` field in config is now optional when using `customImage`
- Backend initialization and execution now supports both Restic and custom Docker containers

## [0.3.1] - 2025-11-16

### Fixed

- Actually added changes from 0.3.0 release. Those were missing due to a merge issue.

## [0.3.0] - 2025-11-16

### Added

- System logs viewer in web UI with filtering by node and log level
- API endpoint `GET /api/logs/system` to query system logs (non-job-specific logs)
- Mesh federation support for system logs - view logs from all nodes
- Navigation link in header to access System Logs page

### Changed

- Updated web UI badge design: gray background now starts after type label (vol/db) for improved visual clarity

## [0.2.1] - 2025-11-16

### Removed

- **BREAKING**: Removed `dev.polarfox.marina.retention` label support. The label was parsed but never actually used - retention policies have always been controlled exclusively by instance configuration in `config.yml`. All targets within an instance share the same retention policy. Remove this label from your volumes and containers if present.

### Changed

- Clarified documentation that retention is configured per-instance, not per-target
- Updated all examples to remove the unused retention label

## [0.2.0] - 2025-11-16

### Added

- Mesh mode to have a unified dashboard for multiple Marina instances
- Password protection for the web dashboard and API
- CHANGELOG.md to track all notable changes
- Automated release workflow on merge to main

## [0.1.2] - 2025-11-15

### Fixed

- Build process improvements
- Fix labels to match repository name

## [0.1.1] - 2025-11-15

### Fixed

- Build process improvements

## [0.1.0] - 2025-11-15

### Added

- Initial release of Marina Docker Backup Orchestrator
- Docker label-based backup discovery
- Restic backend integration
- Volume and database backup support
- Cron-based scheduling
- Pre/post backup hooks
- Container stop/start management
- Multi-destination backup support
- S3 and local storage backends
- PostgreSQL, MySQL, MariaDB, MongoDB, Redis database support
- Docker event listener for dynamic discovery
- Configuration via config.yml and Docker labels

[Unreleased]: https://github.com/polarfoxDev/marina/compare/v1.0.0...HEAD
[1.0.0]: https://github.com/polarfoxDev/marina/compare/v0.14.0...v1.0.0
[0.14.0]: https://github.com/polarfoxDev/marina/compare/v0.13.0...v0.14.0
[0.13.0]: https://github.com/polarfoxDev/marina/compare/v0.12.0...v0.13.0
[0.12.0]: https://github.com/polarfoxDev/marina/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/polarfoxDev/marina/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/polarfoxDev/marina/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/polarfoxDev/marina/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/polarfoxDev/marina/compare/v0.7.1...v0.8.0
[0.7.1]: https://github.com/polarfoxDev/marina/compare/v0.7.0...v0.7.1
[0.7.0]: https://github.com/polarfoxDev/marina/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/polarfoxDev/marina/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/polarfoxDev/marina/compare/v0.4.1...v0.5.0
[0.4.1]: https://github.com/polarfoxDev/marina/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/polarfoxDev/marina/compare/v0.3.1...v0.4.0
[0.3.1]: https://github.com/polarfoxDev/marina/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/polarfoxDev/marina/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/polarfoxDev/marina/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/polarfoxDev/marina/compare/v0.1.2...v0.2.0
[0.1.2]: https://github.com/polarfoxDev/marina/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/polarfoxDev/marina/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/polarfoxDev/marina/releases/tag/v0.1.0
