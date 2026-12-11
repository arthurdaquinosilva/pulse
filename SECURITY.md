# Security policy

## Supported versions

Only the latest release gets security fixes.

## Reporting a vulnerability

Please do not open a public issue. Use GitHub's private vulnerability reporting instead: on the repository, open
**Security → Report a vulnerability**. You should hear back within a week. Include steps to reproduce and the impact
you expect.

## What is in scope

pulse reads kernel data, which includes text chosen by other users (process names, command lines). Bugs where such
input crashes pulse, makes it allocate without bound, or corrupts the terminal are in scope, as are:

- `pulse serve`: the HTTP endpoint. It listens on 127.0.0.1 by default; exposing it with `--listen :PORT` publishes
  host details (hostname, OS, process names with `--top`) to anyone who can reach the port.
- Signals: pulse must never send a signal the user did not confirm, and refuses PID 1 and itself.
- Recordings and the JSON output contain process names, users and command lines. Treat them as you would the output
  of `ps aux`.

Running pulse as root shows more data but grants no extra capability through pulse itself.
