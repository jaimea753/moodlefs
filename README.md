# moodlefs

Mount your Moodle courses as a read-only filesystem (FUSE), using Moodle's web service API.

```
<mountpoint>/<course>/<section>/<activity>/<file>
```

Folder activities keep their subdirectories. Quizzes and surveys are not exposed, nor are
activities without downloadable files (labels, external links, ...).

## Usage

```sh
go build -o moodlefs ./cmd/moodlefs
export MOODLE_URL=https://moodle.example.edu
export MOODLE_TOKEN=...        # your "Moodle mobile web service" token
./moodlefs ~/moodle            # unmount: fusermount -u ~/moodle
```

Flags: `-ttl` (listing cache, default 5m), `-cache` (download cache dir), `-debug`.

Course listings are cached in memory for `-ttl`. Files are downloaded on first open into the
cache directory, keyed by URL and modification time, so changed files are fetched again.
If a refresh fails, the last known listing is served.

## Status

Milestone 1: read-only access to course files. Needs `fusermount3` (or root) to mount.

## Nix

```sh
nix run . -- ~/moodle      # build and run
nix develop                # shell with go, gopls, fuse3
```

After changing dependencies in `go.mod`, update `vendorHash` in `flake.nix` (set it to
`pkgs.lib.fakeHash`, build, and copy the reported hash).
