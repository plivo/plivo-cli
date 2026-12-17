Read this on the SIP trunking path (Build: SIP trunking in SKILL.md: LiveKit, Vapi, Retell, ElevenLabs, xAI, another platform or your own SIP server); also for "Readiness" when a trunk call already works. Rules, card, consent wording and the Result question are in SKILL.md.

# SIP trunking (Zentrunk): platform, trunks, route, test

## SIP-only rules

- Use IDs exactly as the CLI printed them, in lowercase. Copy them from the JSON; never retype them.
- Always pass `--name` on `sip uris create`, `sip trunks create`, `sip credentials create` and `sip ip-acl create`: the API rejects a URI, trunk or IP list without one.
- Passwords go in on stdin only (`--password-stdin`), from `.env`. Never on a command line, in a SIP URI (`sip:user:password@host` is refused) or in chat.
- Quote every `--uri` value: the `;` in `host;transport=tcp` otherwise ends the shell command.
- Pass numbers to `numbers` commands as digits without `+` (`14155551234`); `sip connect plan --number` takes `+14155551234`.
- `plivo sip` create and update, `numbers update` and `numbers compliance create|update|link` act at once without `--dry-run`: the preview is their only check. Deletes need `--yes` ("Write safety").
- List commands return 20 rows: add `--all` before concluding something is missing.
- Trunk calls are read with `plivo sip calls`, never `plivo voice calls`.

## The platform

Ask unless the message or the pre-check (a LiveKit project, a Vapi or Retell config) already says it:

| Header | Question | Options |
|---|---|---|
| Platform | Which platform runs your voice agent? | LiveKit · ElevenLabs · Vapi · Retell |

"Other" covers xAI, another platform and the user's own SIP server. A platform named in the message only sets the recommended Build option: still ask Build (SKILL.md), unless a trunk already carries the number (Readiness). Put the platform on the card (Build). Then the stops below. Then, if not known, the Calls question (SKILL.md): the trunks depend on it, so ask it before section 1, not at the test call. Then section 1.

## Stops before you build

Vapi with an Indian number, and xAI with outgoing calls: the stops in SKILL.md. Also:

| When | Header | Question | Options |
|---|---|---|---|
| A platform whose SIP endpoint is not in India (for example OpenAI Realtime), with an Indian number | Platform | Calls on an Indian number fail when they go to a SIP address outside India (they end 4590). What now? | Switch to Audio Streaming in India: "Your own code over a WebSocket." · Stop here |

OpenAI Realtime is documented over Audio Streaming, not SIP: on "Switch", move to `streaming.md` (SKILL.md change table, row Build).

## 1. Where Plivo sends incoming calls

Skip for outgoing only. Take the address from the platform matrix below:

- **Vapi, Retell, xAI, ElevenLabs:** the fixed host in the matrix. No question. ElevenLabs on an Indian number: `sip.rtc.in.residency.elevenlabs.io`, only with an ElevenLabs India deployment; ask:

| Header | Question | Options |
|---|---|---|
| India deployment | ElevenLabs needs its India deployment for Indian numbers. Do you have one? | Yes, we have it · No, or not sure: "Ask ElevenLabs before going on." |

- **LiveKit:** ask in plain text "Open your LiveKit project's settings and copy its SIP URI (it ends in `.sip.livekit.cloud`). Paste just that address here." Strip any `sip:` prefix. India is a step of its own: pin the project to LiveKit's India region and use `<project>.india.sip.livekit.cloud` (the project's subdomain, then `.india.sip.livekit.cloud`) as the address, not the global one; calls on the global host fail to connect.
- **Other or your own SIP server:** ask in plain text for the host, port and transport the platform documents. Never compose a hostname or guess a transport. Plivo publishes no guide for it: say so.

Then, for LiveKit, ElevenLabs, Retell and a self-hosted server that supports TLS (not Vapi or xAI):

| Header | Question | Options |
|---|---|---|
| Secure | Encrypt calls between Plivo and <platform>? It hides call audio on the way, and Plivo charges extra per minute for it. You can turn it on later. | Not for this test (recommended) · Yes, encrypt them |

Yes means TLS on the address (`;transport=tls`, port 5061 where the platform documents it), `--secure` on the outgoing trunk, and the user turns it on in the platform too.

Check the address answers from this machine (no login, no call):

```bash
plivo sip test --uri "<host>[:port];transport=<tcp|tls|udp>" -o json
```

- TCP or TLS: `result` must be reachable (exit 0). A DNS failure, refused connection or certificate error will break calls: fix the address before creating anything.
- UDP (Vapi): `unknown` (exit 3) is normal, because hosted platforms ignore SIP from unknown addresses. It proves nothing: say so and move on. Readiness accepts it; a passing call is the proof (`go-live.md`).
- `sip test` does not follow SRV records; for a host with one it warns and names the `--uri` that tests the target: run that too. A host that fails while its SRV target answers is not known.
- A pass means the host answers, not that it accepts the call.

## 2. Plan

For LiveKit, ElevenLabs, Retell and Vapi:

```bash
plivo sip connect plan --number +<number> --platform <livekit|elevenlabs|retell|vapi> -o json
```

It takes `--number`, `--platform`, `--direction inbound|outbound|both` (default `both`) and `--uri <host>`. It changes nothing. LiveKit: pass the SIP URI the user gave in section 1 as `--uri <host>` (no `sip:`); without it the plan's `sip uris create` carries a placeholder host, `--uri <project>.sip.livekit.cloud` (India: `<project>.india.sip.livekit.cloud`). A failure in `checks[]` stops the plan (`error.context.checks`): fix it, run again. `requests[]` lists, in order, the origination URI, the credential or IP list, the incoming and outgoing trunks and the `numbers update`, each ending in `--dry-run`; `next_actions[]` lists the platform-side steps. Pass `--direction` to keep only what the call directions need: `inbound` drops the outgoing trunk and its credential (use `both` for Retell); `outbound` drops the URI, the incoming trunk and the `numbers update`. For xAI or another platform, build it by hand from the matrix and "Objects and commands".

Reuse before creating: a trunk made in the console that the pre-check found (`plivo sip trunks list --all -o json`) for this platform and direction, and that passes the Readiness checks below (steps 3 to 6), is reused, not created a second time. Record it under Built as "reused, not built" (nothing here undoes it). One that fails a Readiness check is a finding: say what failed and offer the create below.

Say in plain words what you will create, by name ("An address that sends calls to ElevenLabs, a login ElevenLabs uses to call out, and two trunks, one per direction."), then ask:

| Header | Question | Options |
|---|---|---|
| Create | Create these on your Plivo account? They're free, and nothing changes on your number yet. | Create them · Not now |

## 3. Create the trunks

Name everything `<platform>-in` and `<platform>-out` (add `-2`, `-3` if taken). For each command: run the `--dry-run` preview, check it, run it again with `--yes` in place of `--dry-run`, read the object back with its `get`, note the ID as printed. The Create yes covers each preview that matches the plan; one that differs needs a new yes.

**Incoming:**

```bash
plivo sip uris create --name <platform>-in --platform <platform> [--uri "<host>"] [--transport tls] --dry-run
plivo sip uris get <uri_uuid> -o json                     # the stored uri matches step 1
plivo sip trunks create --name <platform>-in --direction inbound --platform <platform> --uri <uri_uuid> --dry-run
plivo sip trunks get <inbound_trunk_id> -o json           # trunk_direction inbound, trunk_status enabled
```

A fallback URI (`--fallback-uri <uuid>`) is the only re-route when the primary does not answer: recommend one before go-live, not for the first test.

**Outgoing, with a login (LiveKit, ElevenLabs, Retell, most others).** Username: 5 to 20 letters and digits (such as `<platform>agent<4 digits>`; not secret, so show it). Password: 5 to 20 characters from letters, digits and `~!@#$%^&*()_+`, with at least one of those special characters.

| Header | Question | Options |
|---|---|---|
| Password | Your platform needs a password to call out through Plivo. Should I make one? | Make one and save it in .env (recommended): "I won't show it here. You'll copy it from .env into <platform>." · I'll write my own in .env |

To make one without printing it:

```bash
grep -qs '^SIP_PASSWORD=' .env || printf 'SIP_PASSWORD=%s_\n' "$(LC_ALL=C tr -dc 'A-Za-z0-9' </dev/urandom | head -c 15)" >> .env
grep -qsx '.env' .gitignore || echo "Add .env to .gitignore before you commit"   # tell the user; do not edit their .gitignore unasked
```

For "I'll write my own": "Open .env in your editor and add a line SIP_PASSWORD='your password', in single quotes (5 to 20 characters, at least one of ~!@#$%^&*()_+). Tell me when it's saved. Don't paste it here." The quotes matter: the shell that reads `.env` changes or rejects an unquoted `$`, `&`, `(`, `)` or leading `~`. Then:

```bash
( set -a; . ./.env; set +a; printf '%s' "$SIP_PASSWORD" | plivo sip credentials create --name <platform>-out --username <username> --password-stdin --dry-run )
plivo sip trunks create --name <platform>-out --direction outbound --platform <platform> --credential <credential_uuid> [--secure] --dry-run
plivo sip trunks get <outbound_trunk_id> -o json          # trunk_domain: <trunk_id>.zt.plivo.com
```

**Outgoing, with an address list (Vapi, or a platform with published static IPs):**

```bash
plivo sip ip-acl create --name vapi-out --platform vapi --dry-run       # fills in Vapi's published addresses
plivo sip trunks create --name vapi-out --direction outbound --platform vapi --ip-acl <ipacl_uuid> --dry-run
```

`--ip` takes one address or range per flag: repeat it. Never add `/0` or `/1`, or anything wider than the platform publishes. IPv4 only. `--platform` never turns on `--secure`; it prints `recommended: --secure` where the guide uses it: follow the Secure answer.

## 4. The platform side

Plivo cannot see the platform: the user does this, before routing. Give exactly what to enter, from the matrix and the plan's `next_actions[]`:

- Incoming: the number in full (`+<country code><number>`), imported on the platform and tied to the agent (LiveKit: an inbound trunk listing the number **and** a dispatch rule).
- Outgoing: the `trunk_domain` (no `sip:`, no spaces), the username (not the credential's name), and "the password: open .env and copy the value after SIP_PASSWORD=". Vapi: nothing secret; register the number as a bring-your-own SIP trunk number.
- Encryption, if chosen: TLS on the platform side too.
- LiveKit, in its trunk settings: the outbound trunk's `address` is the `trunk_domain` and its `numbers` hold the Plivo number the agent calls from (the caller ID: the outbound trunk needs one). India: `"destination_country": "in"` on the outbound trunk. Encryption: `"media_encryption": "SIP_MEDIA_ENCRYPT_ALLOW"` on both trunks and `"transport": "SIP_TRANSPORT_TLS"` on the outbound trunk (the inbound URI already ends `;transport=tls`).

| Header | Question | Options |
|---|---|---|
| Platform setup | Have you finished the setup in <platform>? | Done · I need help: "Walk me through it." |

LiveKit Cloud only: ask whether the user works with LiveKit's `lk` command-line tool, so the platform side can be commands instead of dashboard clicks:

| Header | Question | Options |
|---|---|---|
| LiveKit CLI | Do you use LiveKit Cloud with its `lk` command-line tool? I can give you the commands to run instead of dashboard steps. | Yes, I use lk · No, I use the dashboard |

Yes: give these, with the values from the Plivo steps, and let the user run them (they act on the user's LiveKit project, which Plivo cannot see). Never print the password or put it on a command line: it comes from `.env`, goes into a file only for the one command (the shell's own `printf`, so no process lists it), and that file is deleted after. Add `"destination_country": "in"` to the outbound file for an Indian number, and the encryption fields above when chosen.

```bash
lk sip inbound create inbound-trunk.json     # {"trunk":{"name":"plivo-in","numbers":["+<number>"]}}
lk sip dispatch create dispatch-rule.json    # {"dispatch_rule":{"name":"plivo-calls","rule":{"dispatch_rule_individual":{"room_prefix":"call-"}}}}
( set -a; . ./.env; set +a; printf '{"trunk":{"name":"plivo-out","address":"<trunk_domain>","numbers":["+<number>"],"auth_username":"<username>","auth_password":"%s"}}' "$SIP_PASSWORD" > outbound-trunk.json && lk sip outbound create outbound-trunk.json; rm -f outbound-trunk.json )
```

No, or no `lk`: the dashboard steps above.

On "I need help", open the guide (`plivo docs show sip-trunking/integration-guides/<slug> -o table`) and walk its platform-side section one screen at a time.

## 5. Route the number (incoming only)

Routing moves all the number's incoming calls to the agent at once. Read the current state (`plivo numbers get <number> -o json`: the rollback from `setup.md`), preview `plivo numbers update <number> --trunk-id <inbound_trunk_id> --dry-run`, then ask:

| Header | Question | Options |
|---|---|---|
| Route | Send calls on <masked number> to your <platform> voice agent? They stop going to <old app or trunk name> until you switch back. I'll do that for you at the end. | Yes, switch it · Keep it where it is |

For a number on nothing, the second sentence becomes "Once routed, it can move to an app or another trunk later, but it can't go back to having none." and the second option "Not now". Run it with `--yes` in place of `--dry-run`. Check: `application` ends `/Zentrunk/Trunk/<inbound_trunk_id>/`. `numbers update --trunk-id` (even `--dry-run`) refuses an outbound trunk or one not on this account. On an Indian number it is refused when the KYC application is not `accepted`, cannot be read, or is missing: fix it in `india.md`, never with `--force`.

## 6. Test calls and the call record

Note the UTC time before the first call. Use the Call in question from SKILL.md for incoming (from an Indian phone for an Indian number). Outgoing: the platform places the call, not the CLI:

| Header | Question | Options |
|---|---|---|
| Call out | Now have <platform> call your phone from <masked number>, using its test or outbound call feature. Answer and talk for 10 seconds or more. <Platform> may bill this call too. | Done, it called me · It didn't call |

The caller ID must be a Plivo number on this account (4190 otherwise). Then the Result question, and:

```bash
plivo sip calls list --since "<UTC time>" --limit 5 -o json        # incoming: add --to-number <digits>; outgoing: --from-number <digits>
plivo sip calls get <call_uuid> -o json
plivo sip calls insights <call_uuid> -o json                        # rtt, jitter, packet_loss, post_dial_delay, plivo_quality_score
```

Records can take a minute: retry before calling it missing. Pass for each direction tested: "Yes, it worked", `hangup_cause_code` 3000 or 3010, duration 10 seconds or more. A 3010 with 0 s does not say who ended it: read the platform's call log. Otherwise go to Debug in SKILL.md. Slow or choppy: Insights (high `rtt` is lag, `jitter` robotic audio, `packet_loss` broken audio).

The report (SKILL.md) adds: "Incoming: trunk <name>, to <host>", "Outgoing: trunk <name>, address <trunk_domain>, login <username>", and "Your SIP password is in .env. Keep it out of git; change it with `plivo sip credentials update` if it leaks."

Docs: the platform's guide, `plivo docs show sip-trunking/integration-guides/<slug>` (slugs in the platform matrix), and `plivo docs show voice-agents/sip-trunking/getting-started/your-first-agent-call`.

## Readiness (read-only)

For "it already works", before the first test call, and before go-live. No Readiness question (no audio). Stop at the first blocking answer. Steps 3 to 5 are for incoming; step 6 for outgoing (and for Retell even when incoming only).

1. `plivo auth whoami -o json`: the account meant, `cash_credits` above 0 (4030 carries no direction, so zero is a risk to incoming too). At 0 or less: `billing_mode` in `plivo account get -o json`; `prepaid` blocks, anything else is not known (`setup.md`, "Credit").
2. `plivo numbers get <number> -o json` (the incoming number, or the outgoing caller ID): on this account, `voice_enabled` true. India: `india.md`.
3. Incoming: read `application`. `Trunk/<id>`: `plivo sip trunks get <id> -o json` shows `trunk_direction` `inbound`, `trunk_status` `enabled`, `primary_uri_uuid` set (without it: 4310). `Application/<id>`: an XML app, not a trunk; stop. Any other shape: report it, do not guess.
4. Incoming: `plivo sip uris get <primary_uri_uuid> -o json` passes "URI checks" and matches the matrix; `authentication_needed` only when the platform challenges Plivo.
5. Incoming: `fallback_uri_uuid` set? Missing is a warning.
6. Outgoing: never judge it by the number's `application`. Check the agent's way out: `plivo sip trunks list --direction outbound --all -o json` has an `enabled` trunk with `credential_uuid` (`plivo sip credentials get <uuid>`) or `ipacl_uuid` (`plivo sip ip-acl get <uuid>`: no `/0` or `/1`, nothing wider than the platform publishes). Its `secure` matches the platform's outgoing transport. The caller ID from step 2 is a Plivo number on this account.
7. Platform-side items (section 4): Plivo cannot see them. Use this session's Platform setup answer; ask only if there is none.
8. `plivo sip test --uri '<uri>'` (section 1), incoming only.

## Reference

### Objects and commands

- **Incoming:** origination URI (`host[:port];transport=udp|tcp|tls`) + inbound trunk + number. **Outgoing:** credential or IP list + outbound trunk; the platform dials the trunk's `trunk_domain`, `<trunk_id>.zt.plivo.com` (the console calls it Termination SIP Domain). Only inbound trunks attach to numbers.
- `plivo sip <group> <verb> --help` is the source of truth for flags. `plivo docs show <path>` prints JSON outside a terminal: add `-o table`.

For xAI or another platform, use the section 3 commands without `--platform`, with `--uri "<uri from the matrix>"` on `sip uris create` and `--ip <ip>/32` (repeated) on `sip ip-acl create`.

Incoming TLS is the URI's `;transport=tls`, not `--secure`. If the platform challenges Plivo on incoming calls, its username and password go on the URI, a different secret from the outgoing one: `( set -a; . ./.env; set +a; printf '%s' "$PLATFORM_SIP_PASSWORD" | plivo sip uris create --name <name> --uri "<uri>" --authentication-needed --username <username> --password-stdin --dry-run )`.

### Write safety

- **Updates that hit live traffic:** `sip trunks update --status disabled|--secure|--uri` and `sip uris update --uri` act at once. `get` the object and record its values first; read the trunk back after. An update keeps the fallback URI; `--fallback-uri ""` removes it.
- **Deletes** need `--yes` and cannot be undone. Deleting a URI also deletes the trunks that use it as primary (their numbers stop routing; the result lists `trunks_deleted` and `trunks_kept`); deleting a trunk detaches its numbers; deleting a credential or IP list breaks the outbound trunks using it. A delete with dependents is refused (exit 5) without `--force` (only with the user's yes). Preview with `--dry-run` (with `--force` for an in-use object). Count its numbers: `plivo numbers list --all -o json | jq '.data.objects[] | select((.application // "") | contains("/Zentrunk/Trunk/<trunk_id>/")) | .number'`. Disabling a trunk is an outage.
- **Replacing a URI:** find its trunks (`plivo api GET /Zentrunk/Trunk/ --query "primary_uri_uuid=<uuid>" -o json`, then `fallback_uri_uuid=<uuid>`), repoint each with `sip trunks update <id> --uri` or `--fallback-uri`, test a call, then delete.
- `sip ip-acl update` replaces the whole list; `sip credentials update` always sets a new password from stdin.

### Platform matrix

Guides: `plivo docs show sip-trunking/integration-guides/<slug>`, `<slug>` = `livekit`, `elevenlabs`, `retell`, `vapi`, `xai-voice-agents` or `other-platforms`.

| Platform | Incoming URI | Outgoing auth | `secure` | Platform side (Plivo cannot see it) | India |
|---|---|---|---|---|---|
| LiveKit Cloud | `<project SIP host>;transport=tcp`; `tls` for secure | credential | recommended; LiveKit secure trunking too: media encryption on both trunks, TLS on the outbound one | inbound trunk listing `+<number>` **and** a dispatch rule; outbound trunk with `trunk_domain`, the caller ID, username, password | pin the project to India; inbound host `<project>.india.sip.livekit.cloud`; outbound trunk `destination_country: "in"` |
| ElevenLabs | `sip.rtc.elevenlabs.io:5060;transport=tcp` or `:5061;transport=tls` (only these two) | credential | recommended; TLS in ElevenLabs' outbound settings | number imported on a SIP trunk with an agent; outbound settings with `trunk_domain` and credential | India deployment, then `sip.rtc.in.residency.elevenlabs.io:5060;transport=tcp` |
| Retell | `sip.retellai.com;transport=tcp` (or `tls`) | credential, **required even incoming only** | off by default; if on, Retell Outbound Transport = TLS | import the number with `trunk_domain` (no `sip:`), username, password, transport; bind incoming and outgoing agents. Imports cannot be edited: delete and re-import | not in Plivo's docs; confirm with Retell |
| Vapi | `sip.vapi.ai;transport=udp` | IP list with the two `/32` addresses in Plivo's Vapi guide | no | register the number (BYO SIP trunk), assign an assistant | **not supported** |
| xAI Voice Agents | `sip.voice.x.ai;transport=tls` (drop any `sip:` the console shows) | none: **incoming only** | not used | add the number to the agent (Direct SIP); allow every Plivo signalling range the xAI guide lists, or the same SIP digest credentials on both sides | not stated; confirm with xAI |
| Other or self-hosted | `<host>[:port];transport=<what it documents>` (TLS usually 5061), no `sip:`/`sips:` scheme, no `user@` part | credential; IP list only for published static IPs | both sides must agree | route the number to an agent; allow Plivo signalling and media; **no digest challenge** to Plivo unless the same credentials are on the URI | must terminate SIP and media in India |

`--platform livekit|elevenlabs|retell|vapi` fills in the host, port and transport on `sip uris create` (LiveKit: the plan prints a `<project>` placeholder; put the user's host in `--uri`) and Vapi's addresses on `sip ip-acl create`; on `sip trunks create` it only checks the trunk. Flags you pass win. A preset checked over 90 days ago makes the CLI warn: compare with the platform's docs.

Self-hosted: allow every Plivo signalling range on 5060 (UDP/TCP) and 5061 (TLS), and media on 10000-30000 (`plivo docs show sip-trunking`, "Signaling / Media IP addresses"). The docs disagree (10000-20000 in one row; 8 or 14 signalling ranges): allow the wider range and all 14.

### URI checks

Breaks or misroutes calls (the CLI refuses most of these on `sip uris create|update`):

- A URL (`http://`, `https://`, any path): Plivo needs the SIP endpoint, not an answer URL.
- A space, no host, a host with characters other than letters, digits, dots and hyphens, a non-numeric port, or `transport=` other than `udp`, `tcp` or `tls`.
- A password inside the URI. Use `--authentication-needed` with `--password-stdin`.
- An IPv6 host; a user part (`user@host`); a private or unroutable host (10.x, 127.x, 192.168.x, 172.16-31.x, 169.254.x, 100.64-127.x, 0.x).
- A host that differs from the documented host for the named platform.
- An Indian number with a non-India endpoint (4590; "Stops before you build").

Fix before go-live: no `;transport=` or one the platform does not document (Plivo's generic guide calls a transport mismatch the most common silent failure; the API examples omit it, the guides set it: follow the guides); a port the guide does not use, or 5061 without `transport=tls`; any parameter other than `transport=`; a host ending in a dot.

### Outgoing details

Give the platform the `trunk_domain`, the credential **username** and the password. SIP OPTIONS health checks: point them at the `trunk_domain` only, at most one every 10 to 15 s. Caller ID: a Plivo number on this account, or 4190; a same-account number gets STIR/SHAKEN attestation A (`plivo docs show sip-trunking/concepts/stir-shaken`).

`--secure` means TLS signalling and SRTP media on that trunk, so the platform must dial over TLS too. TLS or SRTP against a non-secure trunk ends 4110; a secure trunk with the platform on TCP drops calls or loses audio.

Digest (observed): INVITE, 407, then a second INVITE with credentials is normal on a credential trunk. A flow that **ends** at 407, or 4180, means a wrong username or password, or a platform IP missing from the list. Never open the list to `/0` or `/1`: anyone who learns the `trunk_domain` could call on the account.

## Transfer to a human with SIP REFER

- The platform sends REFER with `Refer-To: <sip:+<E.164 number>@<trunk_domain>>`. Only your own `.zt.plivo.com` `trunk_domain` works: other domains, arbitrary SIP URIs and private IPs get 403; a missing or malformed `Refer-To` gets 400. Do not rely on `tel:` or `sips:<IP>` targets. LiveKit sends REFER from `TransferSIPParticipant`: give it this form.
- Plivo answers 202 and reports progress with NOTIFY (100, 180, then 200 or 4xx/5xx); answer each with 200 OK. Never send BYE before `NOTIFY 200 OK`: Plivo sends the agent leg a BYE once the target answers. (The specifications list NOTIFY as not supported: Plivo does not accept NOTIFY from you, but still sends it.)
- After a `NOTIFY 4xx/5xx` the caller is still on the agent leg, in silence: the agent speaks at once, then retries or continues. A dialog that ends after `NOTIFY 100` means the agent leg dropped too early.
- If the target hangs up, the whole call ends. International targets need Geo Permissions. Expect two call records (the transfer leg's within 60 s). Outgoing transfers need two Plivo numbers.
- `plivo docs show sip-trunking/concepts/sip-refer-inbound` and `plivo docs show sip-trunking/concepts/sip-refer`.
- The docs' "Transfer to Human Agent" pages (phone number, SIP login, Multiparty Call; `streaming.md`) are for calls whose answer URL the user's server controls; they name SIP REFER as the way for platforms on a Plivo SIP trunk, which works differently. A Multiparty Call transfer does not fit a platform that answers the calls for the user.
