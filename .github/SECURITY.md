# Security Policy

## Reporting a Vulnerability

Use GitHub's [private vulnerability reporting](https://github.com/bookorbit/story-guide-hub/security/advisories/new) to report security issues confidentially. Do not open public issues for security vulnerabilities.

We aim to acknowledge vulnerability reports within 3 business days and provide a status update within 14 days. Please allow up to 90 days for investigation, remediation, and coordinated disclosure before publishing details. Critical vulnerabilities may be disclosed and fixed sooner when users face active risk.

## Scope

The story guide hub accepts files from the public, so reports about these areas are especially welcome:

- The `.storyguide` reader (`internal/guidefile`): a file that is accepted but should not be, a crash or unbounded work from a crafted upload, or any way for submitted bytes to reach a page or a download unchecked.
- Sign-in, sessions, the CSRF token, the same-origin check and the Turnstile human check.
- Limits and blocks: ways around per-address, per-person or site-wide limits.
- Moderation: reaching `/admin` or the admin commands without being named an admin, or bringing back a deleted guide.
- Anything that writes a visitor's address to disk or to the logs.

## Copyright and Takedown Requests

Requests to remove a guide are not security reports. Each hub shows its takedown contact on its About page.
