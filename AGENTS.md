---
id: irc/iroffer-dinoga
name: iroffer-dinoga (Dinoga)
group: IRC
status: active
stack: [go-1.25, stdlib-only, docker, wireguard]
hosts: [dinoga]
docs: [Notes/KnowledgeBackup/DINOGA.md, Notes/KnowledgeBackup/IRC/iroffer-dinoga/README.md, Notes/KnowledgeBackup/IRC/iroffer-dinoga/docs/REWRITE-PLAN.md, Notes/KnowledgeBackup/IRC/iroffer-dinoga/docs/IMPLEMENTATION-SUMMARY.md]
related: [irc/dcc-protocol, irc/irc-test-client, irc/zoitechat, nibl/niblirc]
keywords: [xdcc, sxdcc, sdcc, dcc, iroffer, packlist, statefile, crc32, resume]
revision: c6bac9fbd312d49f169e5ca89e87bf8ef27e15e0
reviewed: 2026-12-14
---

"Dinoga" XDCC bot: a Go rewrite of iroffer-dinoex (same DCC/XDCC wire protocol
and `iroffer.config` surface), serving classic XDCC/DCC and secure SXDCC/SDCC
over a single shared control port; deployed on `hotio/base` + WireGuard VPN.
Key decisions: the statefile is the authoritative pack list (compact binary
format, ~56 MB at 1M packs); CRC32 is filename-embedded (no sidecars);
duplicate pack filenames are forbidden; resume and queued transfers persist
across restart; packlists are delivered by URL or file only (no per-pack IRC
dumps); SXDCC pinning uses a public-key hash; it auto-imports a drop-in
iroffer binary statefile. Upstream C lives in the `original-dinoex/` submodule
(A/B via `compat/original/`). Tested on the remote `dinoga` host (RAM/disk
constrained) with `irc-test-client`; may serve network mounts at
millions-of-files scale. Workflow: `knowledge_get('dinoga')` (snapshot:
`Notes/KnowledgeBackup/DINOGA.md`); living
docs must be updated in the same change as code.
