# Contributing to the BookOrbit story guide hub

Thanks for your interest in the story guide hub, the website where BookOrbit readers publish and download
story guides. This page covers how to propose a change and what a change has to respect.

## Before you start

- **Issue first.** Open an issue and wait for a maintainer to agree on the approach before writing
  code. A change nobody agreed to may be closed without review.
- **Security issues** are not filed as issues. Use GitHub's
  [private vulnerability reporting](https://github.com/bookorbit/story-guide-hub/security/advisories/new).
  See [SECURITY.md](.github/SECURITY.md).
- **Questions about BookOrbit itself** belong in the [BookOrbit repository](https://github.com/bookorbit/bookorbit).
- Everyone taking part follows the [Code of Conduct](docs/CODE_OF_CONDUCT.md).

## Set up

You need Go (the version in `go.mod`) and Node 22 or newer. [README.md](README.md) shows how to run
the hub locally with the stand-in for GitHub and Turnstile. After changing anything in `ui/`, build the
pages again and restart the server.

```sh
npm --prefix ui ci
npm --prefix ui run build
```

## Before opening a pull request

Run what CI runs. All of it must pass.

```sh
gofmt -l .                # must print nothing
go vet ./...
go test -race ./...
go test -run='^$' -fuzz=FuzzRead -fuzztime=60s ./internal/guidefile/   # when the reader changed
```

Add tests for the behavior a change introduces or fixes, in the existing test files where possible.

## What a change has to respect

The rules that shape the code, in short:

- **Security comes first.** Every request passes the host check, the address checks, limits and, for
  forms, the same-origin check. A new form or route follows the same path through `page`, `post`,
  `signedIn`, `allow` and `captchaPassed`. Admin forms go through `adminForm`. Fail closed.
- **The hub never serves bytes it was sent.** Files are read by `internal/guidefile`, rebuilt field
  by field and written out anew.
- **The reader follows BookOrbit's and may be stricter, never looser.** A file BookOrbit's own writer
  makes must always pass.
- **No page shows guide content.** Facts and counts only. A page is told only what it shows, through
  the views in `internal/web/view.go`.
- **No inline scripts or styles**, no `eval` and no outside fonts.
- **Addresses are never written to disk or logs**, except bans a moderator enters.
- **Everything is bounded**: memory maps, lists, bodies, fields and outgoing requests.
- **User-facing text** is plain, impersonal English, without em dashes.

## Privacy of contributions

Do not commit secrets, personal names, personal email addresses, home-directory paths or any other
absolute local path, including in tests, fixtures, logs and pasted command output. Use the GitHub
noreply address for commits.

## Commits and pull requests

- Keep a pull request to one focused change.
- Write commit subjects in the imperative, in plain English: `Fix the empty scroll on the guide page`.
- Complete the pull request template and disclose any AI assistance. AI help is welcome, unreviewed
  AI output is not; see the [AI usage policy](https://github.com/bookorbit/bookorbit/blob/main/docs/AI_POLICY.md).

## License

By contributing, you agree that your contribution is licensed under the [GNU AGPL v3](LICENSE), as
the rest of the project.
