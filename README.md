# moodlefs

Mount your Moodle courses as a read-only filesystem (FUSE), using Moodle's web service API.

```
<mountpoint>/<course>/<section>/<activity>/<file>
```

Folder activities keep their subdirectories. Quizzes and surveys are not exposed, nor are
activities without downloadable files (labels, external links, ...).

Besides files, moodlefs generates read-only Markdown files from the site's data:

```
<mount>/<course>/_announcements/<date> <subject>.md   course news forum
<mount>/<course>/_forums/<forum>/<date> <subject>.md  other forums, full threads
<mount>/<course>/_grades.md                           your grade report
<mount>/_messages/<person>.md                         private conversations
```

Limits: 100 newest discussions per forum, 100 conversations, 200 newest messages per
conversation. Threads and conversations are loaded when first opened, so they show size 0
in `ls -l` until then. If the site doesn't allow one of these web service functions, that
part is simply missing (the reason is logged).

## Usage

```sh
go build -o moodlefs ./cmd/moodlefs
./moodlefs moodle.example.edu ~/moodle     # unmount: fusermount -u ~/moodle
```

On first run you are asked to log in; the token is saved (mode 0600) in
`~/.config/moodlefs/tokens.json` and reused later. Use `-sso` if your site logs in through
CAS/SAML/OAuth: open the printed URL, log in, then paste the `moodlemobile://token=...` address
your browser fails to open. `-login` forces a fresh login.

Flags: `-sso`, `-login`, `-ttl` (listing cache, default 5m), `-cache` (download cache dir), `-debug`.

Course listings are cached in memory for `-ttl`. Files are downloaded on first open into the
cache directory, keyed by URL and modification time, so changed files are fetched again.
If a refresh fails, the last known listing is served.

## Status

Read-only access to course files, announcements, forums, grades and private messages. Needs `fusermount3` (or root) to mount.
