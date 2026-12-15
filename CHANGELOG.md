# Changelog — spelunky2

## v0.12.2 — 2026-12-15

- Bind each active lobby member `pid` to its observed UDP source IP in `handleState`, allowing same-IP port rebinds for NAT while silently rejecting packets from a different IP so spoofed traffic cannot evict live members or leak edge session IDs.

## v0.12.1 — 2026-12-14

- Handle termination during service restarts. Allow active requests up to six seconds to finish. Long-lived connections can close at the deadline.

## v0.12.0 - 2026-11-05

- Link at first use (prds#131): `/nso` answers the reject packet for a BAAS user no active OpenPak account owns (checked against the account core, positive answers cached five minutes; a core outage lets the player in).
- The player name in a run result is no longer stored: `spelunky2_runs.name` was never read and is dropped at startup (idempotent). Names belong to the account core. Scores stay where they were served from: the rankings contract (`daily`, `best`) the leaderboards core pulls, keyed by BAAS user id.

## v0.11.0 - 2026-11-04

**Account erasure (openpak/prds#120).** `DELETE /internal/accounts/{account_id}/data` on the health listener
(`:22661`), `Authorization: Bearer $ACCOUNT_ERASE_KEY` (unset: 503). It asks the account core
(`ACCOUNT_GRPC_ADDR`, `ACCOUNT_INTERNAL_KEY`) for the account's `switch` links and, in one transaction, deletes
that BAAS user id's rows in `spelunky2_runs`, `spelunky2_tickets` and `spelunky2_sessions`, and drops its in-memory
sessions. Runs are deleted outright (a leaderboard row is the player's own); nothing authored is kept. Idempotent.
Logs `account erased account=<uuid> rows=<n> service=spelunky2`.

## v0.10.0 — 2026-11-03
- Per-request logging: one slog line per HTTP request (method, path, status, ms) on stderr via internal/httplog. Query strings, headers and bodies are never logged; /healthz and /metrics are skipped.

## v0.9.2 — 2026-11-03

**Rewards events survive a restart.** Bumps rewards-emit to v0.3.0: with `REWARDS_EMIT_DATABASE_URL` set the undelivered reward-event queue lives in Postgres (schema `emit`) instead of memory. Unset, behaviour is unchanged.

## v0.9.1 — 2026-11-03

- Everything is durable: issued run tickets (`spelunky2_tickets`) and the session key to BAAS user id
  map (`spelunky2_sessions`) now live in Postgres next to the results. A result is accepted for a
  ticket issued to that player, also after a restart; the duplicate copies, a restart and a forged
  ticket produce no second row and no second rewards event.
- No memory fallback: without `SPELUNKY2_DATABASE_URL` (or while the database is down, retried
  every 15 s) `legacy-lbs` and the rankings listener stay off; the lobby and edge are unaffected.
- Restart test: write, reopen, same boards, no duplicate events.

## v0.9.0 — 2026-11-03

- `legacy-lbs` run results are stored in Postgres (`SPELUNKY2_DATABASE_URL`, pool of 3, table
  `spelunky2_runs` created at start) with the BAAS user id of the session that sent them. Only a
  ticket this process issued to that session is accepted; the 20 repeated copies collapse to one row.
  Without the variable nothing changes: results are logged and kept in memory.
- Rankings contract on `RANKINGS_ADDR` (network `switch`): boards `daily` (today, UTC) and `best`
  (all time), one row per player. The boards stay empty until `SPELUNKY2_SCORE_FIELD` (0, 1 or 2)
  names which of the result's three numbers is the score: that has not been measured yet.
- Rewards events (`spelunky2_ranked_runs` keyed by the run, `spelunky2_daily_runs` keyed by the
  UTC day) for each stored first-seen result, identity `switch` / BAAS user id.

## v0.8.0 — 2026-11-02

- Release from main; replaces the hand-built production image.

## v0.7.3 — 2026-10-24

**Two consoles play together.** Measured in Harbor with two accounts: host, join by code,
ready, and both play the same level with each other's moves. A lobby hands out the edge
and the gameplay sessions only once every player in it is ready: a client given a session
at once stops sending its state and never reaches the edge, so its lobby went stale and
a friend's join found nothing. The code the lobby screen shows ("Your Code", eight hex
digits) is the lobby id itself, and a typed code arrives as the lobby field, so v0.7.2's
code-as-lobby-id mapping is gone again (`/64b` is not called on that path).

## v0.7.2 — 2026-10-24

A lobby's id is its host's `/64b` code when the host has fetched one: the code is what the
client shows and what a friend types (the client's code entry packs five 5-bit indexes,
low first). A join resolves the lobby field as a lobby id, then as a code (as is or
shifted past the five bits the client's comparison ignores), and each player's replies
echo the id the way that player asked for it.

## v0.7.1 — 2026-10-24

`/64b`, `/get` and `/put` key on the client's 64-byte save token instead of looking for the
session key in it: emulating the client's token builder showed the key does not survive the
proof-of-work chaining. Progress blocks are kept in memory.

## v0.7.0 — 2026-10-24

**The whole online stack, from the client's own code.** The lobby server
(`spelunky-v20.mmo.gratis`, 11937/udp: create, join, four-slot records, session
assignment), the edge stream hub on 29489/udp (per-slot byte streams with acks and
fan-out; replaces the dumb relay), run tickets and results on 7853/udp
(`legacy-lbs.mmo.gratis`), and `/64b`, `/get`, `/put` (player code, progress block).
Edge probes now get the one-byte answer Mossmouth's edges give. The `.mmo.gratis` names
need the signed ceiling before consoles reach them. Formats: docs/protocol.md §7.

## v0.6.0 — 2026-10-13

**Dumb relay between gameplay senders.** The 152-byte session packets two
clients spray at the session port are now forwarded to the other recent
sender(s), pairing by recency until `/put` names the lobby. If the edge is a
relay (not a server), movements should start syncing with no further
protocol work; if the client wants server answers instead, the unchanged
stall names the next gap. Pairing is exact for two players.

Multi-port listen and whole-packet logging: `-edge-addr` takes a comma
list (2816 discovery + 29489 session port so far); longer gameplay-phase
packets are logged whole (128-byte cap) for the handshake RE instead of
just their heads.

## v0.5.0 — 2026-10-13

**Echo-reply to edge probes (hypothesis).** The 2-byte `{edge_index, 0x14}`
probe asks with magic 20, and the client's receive path selects the edge
entry by a reply byte & 0x1f — so each probe is answered with its own two
bytes inside a 20-byte reply, zeros elsewhere. If the client advances
(`/put`, gameplay handshake, or a new error), the shape is confirmed or the
next gap names itself. `-edge-echo=false` restores silence for comparison.

**Edge probe listener.** After a successful `/nso` the client resolves
edge-00 through edge-31 and sprays 2-byte UDP probes (`{edge_index, 0x24}`,
8 rounds of 32) at its fixed port 2816/udp, picking by reply latency
(measured live with strace: all 256 to one address, nothing to a second).
`spelunky2d` now listens on 2816/udp (`-edge-addr`, empty disables) and logs
every probe redacted, answering nothing until the reply shape is known.
Needs 2816/udp published on the quadlet, an OCI ingress rule and a host
ACCEPT — without those the probes die upstream (measured: box tcpdump empty
while the client sent 256).

Token from a file: `CONNECTIVITY_TOKEN_FILE` is read when
`CONNECTIVITY_TOKEN` is empty — the house pattern (NPLN titles mount theirs
at `/app/connectivity.token`). Live with the `spelunky2` backend token since
this version.

## v0.3.0 — 2026-10-13

**Shared-connectivity leases.** Every accepted `/nso` registers one
participant generation (`spelunky2` / session / verified player /
`rendezvous`) with openpak/connectivity, so the relay phase has lease IDs to
name when a host/joiner pair forms — two players behind one NAT stay two
participants. Env-gated (`CONNECTIVITY_URL` + `CONNECTIVITY_TOKEN`), stdlib
only, and never fatal: unconfigured or refused, the login succeeds unleashed
and the line says so. Pair relays and edge transport stay unbuilt until
`/put` and `/get` show the lobby shape.

**`/nso` verifies and answers.** The first live capture showed the game
posting its raw BAAS id_token as the whole body and the real server speaking
binary (18-byte reject packet, measured). This version verifies the token
against nx-baas `/internal/switch/identity`, mints a remembered 16-byte
session per token, and answers the hypothesized success packet
(`session[16]` + status zero) — or Mossmouth's own reject packet,
byte-for-byte, on any failure. The client's next request settles whether the
hypothesis holds. Reached via nx-baas's new `NX_SPELUNKY2_URL` forward until
the Traefik cutover.

## v0.1.0 — 2026-10-13

**Capture stubs for Spelunky 2's own backend.** Static scan of the Switch
v1.28.0 main (SDK 13.3.0) confirms a bespoke Mossmouth/BlitWorks stack —
`x.spelunky2.net` HTTPS rendezvous plus `edge-%02d.spelunky2.net` raw-socket
relays — with no NEX, NPLN, Photon, EOS or PlayFab anywhere. `spelunky2d`
serves all four API paths (`/get`, `/put`, `/nso`, `/64b`) as logging stubs:
every request is logged with credentials, codes and names redacted, and
answered 404, so the first Harbor boot writes the protocol spec the real
handlers get built against. Identity lookup against nx-baas is implemented and
unwired pending the `/nso` field name. Ports 22660–22669 claimed. Nothing
console-verified yet; deploy checklist (ceiling, Traefik, quadlet, catalog)
in `docs/protocol.md` §6.
