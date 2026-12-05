Closes #

## What changed

<!-- The problem, the approach, and anything intentionally left out. -->

## Impact

<!-- Briefly explain each area that applies, or write "None": guide files and the reader,
security (routes, forms, limits, sign-in), database, UI, configuration and deployment. -->

## Verification

```text
gofmt -l .
go vet ./...
go test -race ./...
npm --prefix ui run build   (when ui/ changed)
```

<!-- Paste the tail of the real output. Remove secrets and personal paths first. -->

**What you tested by hand, and what you saw:**

**Anything you could not test:**

## Checklist

- [ ] The change is one focused piece of work discussed in the linked issue.
- [ ] A new form or route passes through `page`, `post`, `signedIn`, `allow` and `captchaPassed`, and admin forms through `adminForm`.
- [ ] No page shows guide content, and a page is told only what it shows.
- [ ] No inline scripts or styles, no visitor addresses on disk or in logs, and everything bounded.
- [ ] No secrets, personal names, personal email addresses or absolute local paths.
- [ ] AI assistance is disclosed and every line has been reviewed. See the [AI usage policy](https://github.com/bookorbit/bookorbit/blob/main/docs/AI_POLICY.md).
