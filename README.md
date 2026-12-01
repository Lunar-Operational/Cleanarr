# arr-reaper

arr-reaper is a small Go service that cleans up after unmonitored media. On a schedule it checks every Sonarr series and Radarr movie. Items that have stayed unmonitored past a grace period have all their media files deleted **through the Sonarr/Radarr API**.

> ## ⚠️ WARNING
> **This tool DELETES MEDIA FILES from disk.**
> - **Run in dry-run mode first** (the default) and read the logs.
> - **Enable the Recycle Bin** in Sonarr/Radarr (Settings → Media Management) so deletions are recoverable.
> - **Back up** anything you cannot afford to lose.

## How it decides

For each series/movie, in order:

1. **Monitored** → skipped, and its unmonitored timer is reset.
2. **Has an `EXCLUDE_TAGS` tag** (default `keep`) → skipped.
3. **`REQUIRE_LIST_TAG=true` and it has none of `LIST_TAGS`** → skipped.
4. **No media files** → nothing to do.
5. **Unmonitored for less than `GRACE_PERIOD`** (default 24h, measured from when arr-reaper first saw it unmonitored) → skipped.
6. Otherwise it qualifies and all its files are deleted (or logged, in dry-run).

**Safety cap:** if more than `MAX_DELETIONS_PER_RUN` (default 50) items qualify in one run, the whole run aborts with an error and nothing is deleted.

## "Imported with a list" detection via tags

The *arr API does not reliably record which import list added an item. So arr-reaper uses tags instead:

1. In Sonarr/Radarr go to Settings → Import Lists → edit the list → **Tags**, and add a tag such as `anilist`. Every item that list adds afterwards carries the tag.
2. Set `REQUIRE_LIST_TAG=true` and `LIST_TAGS=anilist,...`.

Only items added **after** tagging get the tag. Tag existing items with the mass editor.

To protect an item permanently, give it the `keep` tag (or any tag in `EXCLUDE_TAGS`).

## Configuration

| Variable | Default | Description |
|---|---|---|
| `SONARR_URL`, `SONARR_API_KEY` | – | Sonarr base URL and API key. Both are needed to enable Sonarr. |
| `RADARR_URL`, `RADARR_API_KEY` | – | Radarr base URL and API key. Both are needed to enable Radarr. |
| `DRY_RUN` | `true` | Log what would be deleted, delete nothing. |
| `INTERVAL` | `2h` | Time between cycles. |
| `RUN_ON_START` | `true` | Run a cycle immediately at startup. |
| `GRACE_PERIOD` | `24h` | How long an item must be continuously unmonitored. |
| `REQUIRE_LIST_TAG` | `false` | Only reap items carrying a tag from `LIST_TAGS`. |
| `LIST_TAGS` | – | Comma-separated tag labels (case-insensitive). |
| `EXCLUDE_TAGS` | `keep` | Comma-separated tags that protect an item. |
| `MAX_DELETIONS_PER_RUN` | `50` | Abort the run if more items qualify. |
| `STATE_FILE` | `/data/state.json` | First-seen-unmonitored timestamps. |
| `HEARTBEAT_FILE` | `heartbeat` next to `STATE_FILE` | Written after each successful cycle. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error`. |
| `LOG_FORMAT` | `text` | `text` or `json`. |
| `HTTP_TIMEOUT` | `30s` | Per-request timeout to the *arr APIs. |

Flags: `-once` (one cycle, exit 0 on success / 1 on error), `-healthcheck`, `-version`.

## Dry-run walkthrough

```sh
cp docker-compose.example.yml docker-compose.yml   # edit URLs, API keys, network
mkdir -p data && chown 65532:65532 data            # the image runs as uid 65532
docker compose up -d --build
docker compose logs -f arr-reaper
```

Log lines show the title, file count and total size of what would be deleted, for example:

```
level=INFO msg="would delete" app=sonarr id=42 title="Some Show" files=24 bytes=41016203264 size="38.2 GiB" dry_run=true
```

One-off run without the scheduler:

```sh
docker run --rm --env-file .env -v "$PWD/data:/data" arr-reaper:latest -once
```

## Going live

1. Enable the Recycle Bin in Sonarr/Radarr.
2. Consider a low `MAX_DELETIONS_PER_RUN` (e.g. `5`) for the first live runs.
3. Set `DRY_RUN=false` and restart. A `LIVE MODE` warning is logged at startup.

## How deletion happens

arr-reaper never touches the filesystem. It lists file IDs per item and calls `DELETE /api/v3/episodefile/bulk` (Sonarr) or `DELETE /api/v3/moviefile/bulk` (Radarr). The *arr database stays consistent and its Recycle Bin setting applies. The series/movie entry itself is kept.

## Healthcheck

After every successful cycle a timestamp is written to the heartbeat file. `arr-reaper -healthcheck` (the Docker `HEALTHCHECK`) succeeds only if that timestamp is within 2× `INTERVAL`. It reads only `INTERVAL`, `HEARTBEAT_FILE` and `STATE_FILE`, so it needs no API keys. A failed cycle writes no heartbeat. This includes an **aborted run (cap exceeded)**, so the container eventually turns unhealthy. That is intended.

## State file

`STATE_FILE` records when each item was first seen unmonitored; it is cleared when the item becomes monitored again. Keep `/data` on a volume so grace periods survive restarts.

## Shutdown

On SIGINT/SIGTERM no new cycles start. An in-flight cycle is allowed to finish, and is cancelled only if it is still running 30s after the signal.

## Build from source

```sh
go build -o arr-reaper ./cmd/arr-reaper
go test ./...
docker build --build-arg VERSION=1.0.0 -t arr-reaper:latest .
```
