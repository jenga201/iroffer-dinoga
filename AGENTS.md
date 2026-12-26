# AGENTS.md — Dinoga

Guidance for AI agents and new contributors. What Dinoga is, its layout, configuration,
build and tests: [README.md](README.md).

## Design decisions to keep

| Decision | Reason |
|---|---|
| The DCC/XDCC wire format is exactly that of iroffer-dinoex | existing IRC clients and other bots depend on it |
| Only the Go standard library, no external `require` in `go.mod` | the build and tests run offline |
| The SXDCC pin is a hash of the public key. Never make a new key because the IP address changed | clients trust the first pin they see |
| The statefile is the pack list. A restart does not scan the files | a million files on a network share take a long time, and pack numbers must stay the same |
| The search for new files reads names only, without `stat` per file | on a network share each `stat` is a round trip |
| No two packs with the same file name | clients cannot tell them apart |
| `xdcc list` answers with a web address; `xdcc send list` sends the file | one message for each pack is too slow for long lists |
| Checksums come from the file name (`name [8 hex].ext`), not from `.md5` or `.sfv` files | |
| SXDCC, SDCC and HTTP share one control port | a VPN usually forwards only one port |

## Rules

- The protocols are specified in [dcc-protocol](https://github.com/jenga201/dcc-protocol).
  Read the spec before you change `internal/dcc`, `internal/xdcc`, `internal/sxdcc` or
  `internal/sdcc`. A protocol change needs a change of the spec too.
- A new directive needs all of these: `internal/config/config.go`, `parse.go`, `env.go`,
  `write.go`, a test in `config_test.go`, `sample.config` and `.env.example`.
- Run `go vet`, `go build` and `go test` before you commit. The Docker command is in the README.
- `original-dinoex/` is the upstream C source, a submodule for reference only. Do not edit it.
  `compat/original/` builds it for comparison.
- The license is GPL-2.0, because Dinoga is derived from iroffer-dinoex. Keep the copyright
  notices and `NOTICE`.
- Never read, print or commit `.env`. `.env.example` is safe to read.
- Update the README in the same change as the code.
