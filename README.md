# BookOrbit Guides

The website where BookOrbit readers share [story guides](https://bookorbit.app). People publish the
`.storyguide` files that BookOrbit exports; others find them by title, author, series or ISBN,
download them and import them into BookOrbit, which checks each guide against its own copy of the
book before using it.

It is one small Go program with its pages built in, an SQLite database and a folder of files. It
runs in 256 MB with room to spare. The pages are drawn in the browser with Vue, from data the server
puts into each one: there is no separate API, and forms are ordinary forms.

## What it does

- **Checks every file** by the same rules as BookOrbit's own reader and stricter: damaged files,
  files changed by hand, and files carrying data the guide never uses are refused. It then writes
  the guide out anew and only ever serves its own copy, without the fixes people made.
  BookOrbit reads that copy as exactly the same guide.
- **Finds duplicates**: the same guide re-exported, and a copy with a few lines changed, anywhere on
  the hub. Guides for the same text are grouped as one book whatever their titles say, from the text
  fingerprint in every file, which must agree with the file's own landmarks.
- **One public guide per person per book**, up to ten per book. A replacement under review leaves
  the current guide public until the replacement is approved.
- **Sign-in with GitHub** (state and PKCE, no scopes, the token handed back at once), for accounts
  at least 30 days old. Browsing and downloading need no account.
- **Cloudflare Turnstile** on sign-in, publishing, downloading, confirming and reporting, verified
  on the server for its site and action, each token once.
- **Moderation**: suspicious guides wait for a moderator, reports from three people hide a guide,
  deleted guides and their copies cannot come back. Admins, named by GitHub id in the settings, have
  a page at `/admin` to approve, hide, delete and ban; a command line does that and the rest.
- **Limits** per address, per person and for the whole site, with addresses that keep hitting them
  blocked for an hour; requests another site makes a visitor's browser send never count against
  them. Addresses are never written to disk.
- **Bounded work**: the shape of every upload is checked before anything is built from it, one
  upload is read and checked at a time, and every check has a fixed budget.

## Run it locally

Build the pages first (Node 22 or newer). They are built into the program, so after changing
anything in `ui/`, build them again and restart the server.

```sh
npm --prefix ui ci
npm --prefix ui run build
```

Then start the hub:

```sh
go run ./cmd/devstub &   # stands in for GitHub and for Turnstile's check, on 127.0.0.1:8090
HUB_DEV=1 HUB_ADDR=127.0.0.1:8080 HUB_PUBLIC_URL=http://localhost:8080 HUB_DATA_DIR=./data \
HUB_GITHUB_CLIENT_ID=dev HUB_GITHUB_CLIENT_SECRET=dev \
HUB_GITHUB_OAUTH_URL=http://127.0.0.1:8090 HUB_GITHUB_API_URL=http://127.0.0.1:8090 \
HUB_TURNSTILE_SITE_KEY=1x00000000000000000000AA HUB_TURNSTILE_SECRET=dev \
HUB_TURNSTILE_VERIFY_URL=http://127.0.0.1:8090/turnstile/v0/siteverify HUB_MIN_FREE_DISK_BYTES=0 \
go run ./cmd/guidehub serve
```

Open <http://localhost:8080>. `1x00000000000000000000AA` is Cloudflare's test site key, which
always passes. `HUB_DEV=1` only works on localhost; anywhere else the hub needs HTTPS and real
GitHub and Turnstile keys, and refuses to start without them.

## Develop

```sh
go vet ./...
go test -race ./...
go test -run='^$' -fuzz=FuzzRead -fuzztime=60s ./internal/guidefile/
```

| Package | What it holds |
| --- | --- |
| `internal/guidefile` | The `.storyguide` reader, its rewriting, fingerprints and the flags that hold a guide |
| `internal/hub` | What happens to a published guide: refused, held, replaced or taken |
| `internal/store` | The SQLite database: people, sessions, books, guides, search, reports, bans |
| `internal/blobs` | Guide files on disk, named by their SHA-256 |
| `internal/web` | Pages, sign-in, the human check, limits and every other check on a request |
| `ui` | What the pages look like: Vue, built into `internal/web/static` |
| `internal/admin` | The moderator's command line; the admin page is in `internal/web` |
| `cmd/guidehub` | `serve`, `admin`, `healthcheck` and `version` |
| `cmd/devstub` | The local stand-in for GitHub and Turnstile; never deployed |

The file format is BookOrbit's: see `docs/STORY_GUIDE_FILE.md` in the BookOrbit repository. The
sample file and test vectors in `internal/guidefile/testdata` come from there. When BookOrbit's
format gains a field, the hub must learn it before BookOrbit writes it, or the hub leaves it out.

[Deploying](docs/DEPLOY.md) covers the server, Nginx Proxy Manager, GitHub, Turnstile, backups and
moderation. Proxy configuration is in `deploy/nginx-proxy-manager`.

## Contributing

Read [CONTRIBUTING.md](CONTRIBUTING.md) first. Report security issues privately, as described in
[SECURITY.md](.github/SECURITY.md). Everyone taking part follows the
[Code of Conduct](docs/CODE_OF_CONDUCT.md).

## License

[AGPL-3.0](LICENSE), as BookOrbit.
