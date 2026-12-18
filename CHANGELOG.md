# Changelog

All notable changes to the Plivo CLI are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.6.0] - 2026-12-18

### Added

- `plivo stt transcribe --file` turns a recording into text, billed per second
  of audio, so it needs `--yes`. It takes WAV, MP3 or raw samples (with
  `--encoding` and `--sample-rate`), up to 8 MiB. Set `--language`: without it
  the audio is read as Hindi. `--language multi --languages hi,en` is for mixed
  speech, `--keyterm` names words to expect, and `--utterances` adds the timed
  pieces of speech to the JSON output. `plivo stt models` lists the models and
  their languages.
- `plivo voice calls make` takes the rest of the machine-detection settings:
  `--machine-detection-url`, `-method`, `-time`, `-maximum-speech-length`,
  `-initial-silence`, `-maximum-words`, `-initial-greeting`, `-silence` and
  `-answer-time`. A number outside Plivo's range is refused before any request.
- `plivo account applications update --fallback-answer-url` sets the backup
  answer URL.
- `--sign-form stream|legacy` on `plivo voice streams test`, `simulate` and
  `readiness`, and `signed_form` in their JSON output.
- `plivo sip connect plan --platform livekit` adds the caller ID and secure
  trunking steps for each direction, and the India steps for a +91 number.
- The `plivo-voice-agent` skill can build an agent on the `plivo-voice-agent`
  Python package (`references/plivo-agent.md`), next to the echo test and your
  own agent.

### Changed

- `plivo voice streams test`, `simulate` and `readiness` sign the WebSocket
  upgrade over the stream URL as written, as Plivo does now. `--sign-form
  legacy` signs the `http://` form used before 23 November 2026. A refused
  upgrade is `AUTH_FORBIDDEN` (exit 2) and names the form it used.
- `plivo docs search` returns pages that match any of your words, with the pages
  that match the most words first. A page used to need every word.
- `plivo voice streams test --to` refuses an address without a `ws://`,
  `wss://`, `http://` or `https://` scheme and a host (`BAD_FLAG` on `--to`)
  before it connects.
- The `plivo-voice-agent` skill never turns a signature check off, sends test
  calls only to your own phone, asks before each billed call, and checks an
  Indian number's current status before linking it or calling.

### Fixed

- Built with Go 1.26.12, which fixes four vulnerabilities in Go's `net/http`
  and the packages around it (GO-2026-7037, GO-2026-7049, GO-2026-7051 and
  GO-2026-7052).

## [1.5.1] - 2026-12-10

### Added

- The `plivo-voice-agent` skill has the echo test back: a small test agent that
  repeats what the caller says, with no AI and no keys, so the number, the
  app, the temporary link and the audio path can be checked before a real
  agent exists (`references/echo-test.md`, and an Agent question that offers
  it). `plivo skill install voice-agent` installs the new file.
- The same skill asks which voice speaks an agent's replies, Plivo TTS
  (recommended) or the agent's own voice, when the user raises it or builds
  from Pipecat's example. Plivo TTS goes to the `plivo-tts` skill and Pipecat's
  `PlivoTTSService` (Pipecat 1.18.0 or later).

### Changed

- `--dry-run` works without a login. With no login, or a 30-day sign-in that
  has run out, it prints the request with `YOUR_AUTH_ID` in place of your auth
  ID and sends nothing; it used to exit 2 (`AUTH_MISSING` or `AUTH_EXPIRED`).
  A few commands read before they preview: `numbers update --trunk-id` previews
  without its trunk check, and `sip ip-acl delete` and `voice streams forward`
  stop with `AUTH_MISSING` or `AUTH_EXPIRED`, with no request sent. A real call,
  a `--profile` that does not exist and a sign-in server the CLI will not send
  to fail as before.
- `plivo docs search` reads every page of the docs site, 375 today (the index,
  `llms.txt`, lists 119). The first search of the day takes up to 30 seconds;
  the text is cached for 24 hours. `plivo docs list` still lists the index, says
  so in its help, and its `-o json` rows gain `summary`.
- `plivo login` explains the one refusal a person can act on: an approval is
  tied to the network of the browser that gave it, so a URL pasted on a machine
  on another network is refused, and that attempt is used up. The login help,
  the README and the `plivo-cli` skill no longer say pasting the URL works for
  SSH, WSL, containers and VMs in general: it works when the browser and the
  machine reach the internet the same way. A CI runner, or a server on another
  network than your browser, cannot sign in yet.
- The `plivo-tts` and `plivo-cli` skills point at `plivo-voice-agent` instead of
  `plivo-audio-streaming` and `plivo-sip-trunking`. `plivo-voice-agent` says to
  read `https://plivo.com/docs/<path>.md` when `plivo docs` fails, instead of
  running it again.

### Fixed

- `plivo docs search` and `plivo docs show` failed with HTTP 404: the docs moved
  to `plivo.com/docs` and `llms-full.txt` is gone. They now read the site's
  `llms.txt`, its sitemap and each page's Markdown. `docs show` reads one page
  from a path or a URL (a `docs.plivo.com` URL still works) and finds a title
  through the index. A page that answers 404 is skipped without making every
  later search rebuild the cache, and the cached copy stands in for a 5xx as
  well as for a network error.

## [1.5.0] - 2026-12-07

### Added

- `plivo voice calls stats` counts the calls on each of your numbers, by
  direction, and how many were answered. The window is UTC, the last 7 days
  by default and at most 31 days within the last 90. Child legs are left out
  unless `--include-legs`; `--number` reads one number's outbound and inbound
  calls.
- `plivo voice caller-ids list`, `get <number>`, `create <number>` and
  `verify <verification_uuid> --otp` list verified caller IDs and verify a new
  one, with a passcode by SMS or, with `--channel call`, by voice call.
  `create` needs `--yes`, as it sends something to a phone. Plivo refuses an
  Indian (+91) number; the command says to use a Plivo India number.
  `voice streams readiness` names `caller-ids create` for an unverified
  caller ID.
- `plivo account pricing --country IN` shows a country's rates: SMS, MMS, voice
  by kind of number and prefix, numbers and WhatsApp. `-o json` has the whole
  answer, with the SMS rate of every network. The API names no currency or
  unit, so the command says so.
- `plivo account applications list --app-name` filters by name.
- `plivo account applications update --sip-auth-type ip_acl|credential|
  ip_acl_and_credential|none`, `--ip-acl` and `--credential` set how an
  application's SIP calls authenticate, with the UUIDs of the SIP
  Authentication API. `none` clears it. A combination that does not fit is
  refused before any request.
- `plivo voice multiparty participant add --role ai-agent` adds an AI agent to
  a Multi-Party Call, with `--ai-agent-stream-service-url` (required),
  `--ai-agent-stream-content-type`, `--ai-agent-stream-status-callback-url`,
  `--ai-agent-stream-status-callback-method` and a repeatable
  `--ai-agent-stream-extra-headers key=value`.
- `plivo sip connect plan --direction inbound|outbound|both` plans one side of
  the connection, and `--uri <host>` puts your host in the URI step (for a +91
  number it warns when the host is not the platform's India host). An inbound
  Retell plan includes the outbound trunk Retell needs.
- `plivo tts speak --text-normalization=false` reads numbers and dates as
  written. `--format` also takes `f32`, `wav-f32`, `wav-mulaw` and `wav-alaw`;
  `--sample-rate` is checked against the rates the format offers, and a
  `--seed` outside 0 to 2^53-1 is refused, both before any request.
- `plivo tts pronunciation-dictionaries list|get|create|delete`, and
  `tts speak --pronunciation-dictionary <id>`.
- `plivo skill install voice-agent` (also in `skill install all`) installs a
  skill for putting a voice agent on calls over Audio Streaming or SIP
  trunking, with the India checks: a `SKILL.md` and eight reference files.
  Skills can now be folders: `skill install`, `skill list`, `skill update` and
  `skills.sh` handle every file and keep the files you added.
- The text-to-speech skill now also serves voice agent builders: voice and
  language, the audio format for Pipecat, LiveKit Agents or your own WebSocket
  code, barge-in, word timestamps, latency and cost. The audio-streaming skill
  asks which text-to-speech to use, Plivo by default (Pipecat 1.18.0 or later
  has `PlivoTTSService`).
- `install.sh` and `install.ps1` end with the Plivo logo.

### Changed

- **Removed:** `plivo tts lexicons` and `tts speak --lexicon`. The
  Text-to-Speech API calls a saved list of pronunciation rules a pronunciation
  dictionary, and its Lexicons routes answer 404, so both failed for every
  user. Use `tts pronunciation-dictionaries` and `--pronunciation-dictionary`;
  there is no alias.
- `plivo lookup` needs `--yes`, as each lookup is billed: without it, it
  refuses with `DESTRUCTIVE_REFUSED` (exit 5). `--dry-run` previews the request
  and the price and sends nothing. Update scripts that call it.
- `plivo voice calls streams start` without `--content-type` sends
  `audio/x-l16;rate=8000`, the API's default, not the 16000 it sent before. A
  note on stderr says which codec was picked (not with `-q`).
- `plivo api` masks secrets in the body and in the URL query it prints under
  `--dry-run`, `--explain` and `--log-level debug`, and in a network error.
  A body that starts like JSON but does not parse is hidden whole. The request
  itself is sent unchanged.
- `plivo skill update` judges each file of a skill folder against the versions
  of that file a release shipped: an edit is kept, while a copy left half
  updated, or holding a file a newer version dropped, is not an edit. A file it
  cannot read is kept, and the message names the file.
- `plivo tts speak` takes text up to 20,000 characters (it was 5,000). Without
  `--timeout` it waits 30 seconds plus one second for every 50 characters of
  text, so a long text is not cut off after it was billed. `plivo tts voice`
  and `tts voices -o json` show `is_owner` and `created_at`.
- The `plivo support` help no longer says tickets are raised with `plivo ask`:
  `ask` answers questions and debugs, and tickets are raised by asking Buddy in
  the CX Console.

### Fixed

- `plivo api` on Git Bash: a leading-slash path such as `/Application/` was
  rewritten to `C:/Program Files/Git/Application/` and every request came back
  404. The Git install folder is cut off, with a note on stderr, and a
  drive-letter path it cannot place is refused with a hint naming
  `MSYS_NO_PATHCONV=1`.
- `plivo --version` and `-v` work before a global flag.
- `plivo verify sessions create --app-uuid` is optional: the API uses the
  account's default application.
- `skill install --project` and `skill update --project` follow Windows
  junctions, and a symlink that leads to one, when they check that a path stays
  inside the repository.

## [1.4.1] - 2026-11-18

### Added

- `plivo tts voice <voice_id>` shows one voice: its languages, accent,
  description, whether it supports lexicons, and a sample URL that works for
  an hour. `tts voices -o json` carries the same `lexicon` flag.

### Changed

- `tts speak --language` takes `en-US`, `en-GB`, `en-IN` and `en-AU` along
  with `auto` and the Indian-language codes, in any letter case. A bare `en`
  is refused before any request, with a hint to pick the regional code the
  voice speaks. `tts voices --language en` still lists every English voice.
- The text-to-speech skill (`skill install tts`) matches the live API: the
  current voice IDs, the regional English codes, the `lexicon` flag and the
  fields of the realtime `done` event.

### Fixed

- `voice streams forward` accepts the signature Plivo puts on a stream from
  23 November 2026, computed over the `wss://` address, and still accepts the
  earlier `http://` one. v1.4.0 and earlier refuse every stream with 403
  `invalid Plivo signature` from that date, so upgrade before then. The voice
  and audio-streaming skills say so.
- `voice streams forward` opens its default localhost.run tunnel again. It
  failed with `localhost.run did not announce a URL within 25s` because
  localhost.run now issues `*.app.lhr.life` addresses. Setups with ngrok on
  the path were not affected.

## [1.4.0] - 2026-11-17

### Added

- `plivo org list`, `plivo org use <organization>` and `plivo org current`
  switch between the organizations you approved in one login, with no new
  login. `auth list` and `org current` show a `credential` field.
- `plivo auth use` accepts an organization name or an auth ID, and `auth
  list` shows profiles in name order.
- A Plivo logo banner after `login`, `upgrade` and `skill install`. It prints
  only on an interactive terminal at least 56 columns wide, never in CI, with
  `--quiet`, or with `PLIVO_NO_BANNER` set.

### Changed

- `plivo login` and `plivo org use` no longer store an account key on your
  machine. The profile runs on a 30-day sign-in through the Plivo gateway, so
  a CI runner, container or coding agent must log in again at least every 30
  days. There is no environment variable, flag or paste route for a raw key.
- A `login` or `org use` that lands on a profile that holds a key converts
  it: the key is deleted after the save and one line says so.
- `org use` makes one request as the organization before it removes a key, so
  a refusal (a role that cannot view API credentials, or required single
  sign-on) leaves the profile and its key as they were.
- `plivo logout` of the last profile, and a fresh `plivo login`, end the
  previous sign-in on Plivo's side (best effort) and say whether it was ended.
  Logging out one of several profiles leaves the sign-in the others use.
- A member whose role cannot view API credentials can no longer sign in to or
  select that organization (`AUTH_FORBIDDEN`).
- `voice streams forward` on a profile with no key refuses with
  `RAW_KEY_REQUIRED` before any request, unless `--insecure-skip-signature`
  is passed. `voice streams test`, `simulate` and `readiness` send unsigned
  requests.
- On a keyless profile, the regional `agents` generate command, the agent
  token commands and regional API bases are not available yet. Each refuses
  with an error code and a hint.
- Downgrading: an older CLI treats a keyless profile as logged out, and when it
  rewrites `config.toml` it drops `[user]`, which orphans the keychain
  sign-in. Log in again after a downgrade.

## [1.3.3] - 2026-11-12

### Added

- `plivo tts` turns text into speech with Plivo's text-to-speech API.
  `tts voices` lists the voices (`--language` and `--gender` narrow the
  list), `tts speak` writes an audio file (wav, mp3, mulaw, alaw or pcm, up
  to 5,000 characters), `tts lexicons list|get|create|delete` manages
  pronunciation lexicons, and `tts usage` shows the characters and audio
  generated so far. `speak` is billed per character, so it refuses to run
  without `--yes`; `--dry-run` previews the request and the character count
  first. Realtime text-to-speech is a WebSocket API with no CLI command: the
  skill below covers it.
- `skill install tts` installs the text-to-speech skill. Your agent picks a
  voice, checks your credit, previews the request and sends it only after
  you agree.
- `skill install call-forwarding` installs a skill for debugging forwarded
  calls: `ForwardedFrom` on an answer URL, a forwarded leg that fails, or a
  `Diversion` header on a SIP trunk.
- `voice streams simulate --forwarded-from <number>` requests the answer URL
  as Plivo does for a forwarded call, with `ForwardedFrom`. Together with it,
  `--forwarded-cause` (such as 486) and `--forwarded-reason` (such as
  `UserBusy`) add `ForwardedCause` and `ForwardedReason`.
- `voice endpoints create --agent <agent_uuid>` and `voice endpoints update
  <endpoint_id> --agent <agent_uuid>` link a SIP endpoint to a Plivo CX
  agent, so the agent answers the calls the endpoint makes. `--agent` does
  not combine with `--app-id`. If the link fails after a create, the
  endpoint is kept and the error gives the command that links it.
- The skills also install as a Google Antigravity plugin (`agy plugin
  install https://github.com/plivo/plivo-cli/tree/main/antigravity/plivo`)
  and as a Codex plugin (`codex plugin marketplace add plivo/plivo-cli`,
  then `codex plugin add plivo@plivo`).

### Changed

- The Claude Code plugin, the Gemini CLI extension and the Antigravity
  plugin carry seven skills: the five of 1.3.2 plus text-to-speech and call
  forwarding.
- The `plivo-cli` skill routes text-to-speech and forwarded-call requests
  to the matching skill, and lists `tts speak` as a command that spends
  credit.

## [1.3.2] - 2026-10-28

v1.3.1 was tagged but never released: its changes ship in this release.

### Added

- `voice streams simulate --answer-url <url>` does what Plivo does when a
  call reaches your answer URL, from this machine and without placing a
  call: it requests the URL with the fields Plivo sends (signed with
  X-Plivo-Signature-V3 when you are logged in), checks the reply and its
  `<Stream>`, then streams a tone to that WebSocket as `voice streams test`
  does. `--xml-only` stops after the XML.
- `voice streams readiness <number>` checks that a number is ready for a
  streamed call (voice enabled, India compliance, an application with an
  answer URL), then simulates the call. `--from`, `--to` and `--answer-url`
  check an outbound call instead: the caller ID, India rules and credit.
  The result is `ready`, `not_ready` or `unknown`. It places no call and
  changes nothing. Neither command requests a Plivo-hosted answer URL (a
  console flow or an agent), where a request would run it for real.
- `agents update --file flow.json --allow-node-deletion` removes the nodes
  the file leaves out. Without the flag the API refuses such an update
  (422), and the error now names the flag.
- The five product skills install as a Claude Code plugin, kept current
  with this repository: `/plugin install plivo --marketplace plivo/plivo-cli`
  (Claude Code 2.1.275+; on older versions run
  `/plugin marketplace add plivo/plivo-cli`, then
  `/plugin install plivo@plivo`). Owners of a Claude organization can add
  `https://github.com/plivo/plivo-cli` under Organization settings > Plugins
  & skills to give every member the skills.
- The same skills install as a Gemini CLI extension:
  `gemini extensions install https://github.com/plivo/plivo-cli`.
- `skill install agents` installs the CX agents skill, which builds, tests
  and publishes Plivo CX agents (AI conversation flows). `skill list` shows
  it first and `skill install all` includes it; a bare `skill install` still
  installs the CLI skill. Other agents can install it with
  `npx skills add plivo/plivo-cli --skill plivo-cx-agents`.
- `voice calls list --live` lists the calls in progress.
- `--show-secrets` shows auth tokens and passwords in API responses. They
  now read `[REDACTED]` by default (see Changed).
- `PLIVO_API_URL` sends every API request to a server on this machine
  (localhost, 127.0.0.0/8 or ::1), to see exactly what the CLI sends. Any
  other host is refused.
- `account applications delete --cascade=false
  --new-endpoint-application <app_id>` moves the app's endpoints to another
  app instead of leaving them detached.
- `numbers compliance list --number-type national`.
- `voice calls record --record-channel-type mono|stereo` (stereo puts each
  leg on its own channel), and `--transcription-type` with
  `--transcription-url` on `voice calls record` and
  `voice conferences record`.
- `--timeout` takes a duration such as `90s`, as well as seconds.
- `--schema` describes the result that the diagnose commands, `sip test`,
  `voice streams test` and `sip connect plan` print under `-o json`.
- Deleting a SIP URI lists the trunks that went with it in `trunks_deleted`
  and the ones still there in `trunks_kept`.

### Changed

- Auth tokens and passwords read `[REDACTED]` in every output format and in
  `plivo api` output, unless you pass `--show-secrets`: a subaccount's
  `auth_token` and `new_auth_token`, an endpoint's `password`. Keys and
  their order are kept. `account subaccounts create` still shows the new
  token once. Agent flows come back as sent: the server masks their secrets.
- `sip uris create|update` send a `sip:` or `sips:` URI host first, the form
  the API takes: `sip:` is dropped, `sips:` becomes `;transport=tls` (port
  5061 when none is given), and `sips:` with another transport is refused.
  The CLI prints the form it sent. The API rejects both schemes, so these
  creates used to fail.
- `messaging sms 10dlc brands create` registers a brand from a 10DLC
  profile and requires `--profile-uuid`; the company's details live on the
  profile. `--brand-type` (STANDARD or STARTER) is sent only when given, so
  the API's default applies. `brands update` is gone from the help and
  refuses: the API has no brand update.
- `messaging sms 10dlc campaigns update` requires `--yes` (or `--dry-run`
  to preview), as each update is charged.
- `voice conferences stop-record` requires `--yes`, like `hangup`.
- `voice endpoints create` requires `--alias`, as the API does.
- `voice calls make --machine-detection` takes `true` or `hangup`; leave it
  out for none. `none` used to be sent to the API.
- `voice calls make` sends `answer_method` GET only for the built-in demo
  answer URL. Your own answer URL gets the API's default, POST, unless you
  pass `--answer-method`.
- `lookup` names its price in its help (USD 0.004 per request) and notes
  the charge on stderr on each run.
- Refused before any request:
  - an empty or blank value for a required flag; an empty, `.` or `..` ID;
    a control character in a `plivo api` path;
  - `--timeout` of 0 or less (it used to become 30 seconds);
  - `voice calls make` with a `--from` that isn't an E.164 number, or a
    `--to` part that is neither an E.164 number nor a `sip:` URI;
  - `voice calls streams start --bidirectional` with an outbound or
    both-ways audio track;
  - a SIP URI with a user part (`sip:user@host`), which the API rejects; a
    SIP trunk ID that isn't digits; a SIP call ID that isn't a UUID;
  - private, loopback, link-local, carrier-grade NAT, benchmarking,
    multicast and reserved addresses in `sip ip-acl create|update` and as a
    SIP URI host, which Plivo can never reach (a range wider than its block
    is still only warned about);
  - an `account usage` window that holds no day.
- `--dry-run` covers local changes too: `auth use|remove`, `logout`,
  `config set`, `config telemetry`, `login`, `upgrade`, `voice streams test`
  and `docs --refresh` print what they would do and change nothing.
  `ask -i` refuses `--dry-run`.
- `plivo api` and every other command no longer follow a redirect. A 3xx
  exits 3 and names where it pointed (and a missing trailing slash, the
  usual cause).
- `plivo api` gives an HTTP error the code and exit code any other command
  gives it: a 404 is `RESOURCE_NOT_FOUND` (exit 1), a 401 exit 2, a 429
  exit 4. It used to report every one as `UPSTREAM_ERROR` (exit 3), though
  its help promised the CLI's codes. The status is still in `status_code`
  and the API's body in `context.upstream`.
- `ask` and `diagnose` refuse an assistant URL (`PLIVO_BUDDY_URL` or
  `[buddy].url`) that is plain http to another host.
- Flags the API never read are hidden and print a note when used. They
  still run, as before, and send nothing: `voice calls record --both-legs`
  (both legs are always recorded) and `--transcribe` (nothing was
  transcribed; use `--transcription-type`), the same `--transcribe` on
  `voice conferences record`, `numbers masking sessions create --mode` and
  `--virtual-number`, `verify sessions create --alpha-sender`, and
  `--limit`, `--offset` and `--all` on `voice multiparty participant list`,
  which returns every participant at once.
- `numbers masking sessions list` rows are at `data.response.objects` and
  `verify sessions list` rows at `data.sessions`, where the API puts them;
  `--all`, `-o jsonl` and `-o csv` follow them.
- The CLI, audio-streaming, Voice XML and SIP trunking skills describe
  these changes, and keep the older behaviour for older installs. The CX
  agents skill sets UUID v4 node ids, uses the current AI nodes, installs
  the CLI when it's missing, and before an update replaces the nulls in a
  fetched agent with values each node's schema takes.
- Built with Go 1.26.10, which fixes GO-2026-6809.

### Fixed

- IDs went into request paths unescaped, so `#` and `?` cut the path short:
  `voice conferences hangup 'team#2'` hung up conference "team", and
  `voice conferences stop-record '#'` sent `DELETE /Conference/`, which hangs
  up every conference. IDs are now escaped, and `--dry-run` shows the
  escaped URL.
- A redirect could carry a request's credentials and body to another port
  or host.
- `account applications delete --cascade=false` behaved like no flag, and
  the API deleted the app's endpoints. It now keeps them, detached, and the
  confirmation says which happens.
- 10DLC brands and campaigns were read with the wrong shape and field names
  (`get` printed blanks; lists showed empty status columns), campaign
  create and update sent fields under names the API ignores, and number
  links called an endpoint that doesn't exist. They now match the API:
  sample messages, opt-in, opt-out and help fields, the required `vertical`,
  and links through the campaign's Number endpoint.
- `messaging sms tollfree submit` sent fields the API doesn't take and
  printed a blank ID. It now sends the profile, use case, summary, message
  sample, opt-in details, volume and number the API defines, and `get`
  takes the request's `uuid`.
- `voice multiparty` mute and hold called endpoints that don't exist; they
  now set the participant's `mute` and `hold`.
- `voice conferences member kick` hung the member's call up instead of
  removing it from the conference, and `member play` sent `urls` where the
  API takes one `url`.
- `voice calls streams start` sent its status callback under a name the API
  ignores (`status_callback_url` now).
- `numbers masking sessions get` and `list` printed empty fields: the API
  nests a session under `response`, with `created_time` and `expiry_time`.
- `verify sessions validate` posted to an endpoint the API doesn't have;
  it now posts to the session.
- `voice multiparty get`, `list` and `participant list`, and
  `voice calls streams get`, read fields under names the API doesn't send.
- Endpoint, subaccount and application tables and `--schema` read field
  names the API doesn't send (`application`, `created`, `modified`,
  `default_app` are the real ones).
- `--schema` listed fields the API doesn't send: `api_id` in list rows,
  `total_count` on call, recording and message lists, a message's `text`,
  a conference's `resource_uri`, a number's `app_id`.
- `numbers search` printed nothing when the API declined a search; the
  API's reason now goes to stderr.
- `diagnose -o json`, and `diagnose` off a terminal, exited 3 on answers
  with `//` or `/* */` comments, trailing commas, or a confidence given as
  a number, as "moderate" or not at all. These are read now; with no
  confidence, `confidence` is null.
- `voice streams forward` killed outright left the app on the tunnel URL
  and the tunnel running. The next run on that app restores the real answer
  URL and, on macOS and Linux, stops the tunnel.
- `docs --refresh` showed the old cached copy, exit 0, when the refresh
  failed, without saying so. It now names the error and the copy's age.
- A `--query` whose result grows on each step (`[@,@] | [@,@] | ...`) could
  use all memory. A result over its size budget, or a search that runs too
  long, is now an error.
- Two CLI commands changing `~/.plivo/config.toml` at once could lose one
  change. Changes now take a lock (waiting up to 10 seconds).
- `auth remove --dry-run` removed the profile and deleted its keychain
  token.
- `skill install --project` followed a symlinked skill folder or SKILL.md
  out of the repository and wrote there. A link that stays in the
  repository still works.
- `skill update` and `skill list` skipped the Codex skills folder.
- `plivo login` offered the skills again in each new agent; it now asks once
  per machine, as documented.
- The `plivo feedback` scrubber let bearer tokens and Indian PAN and Aadhaar
  numbers through; they are now redacted.
- `sip trunks update --direction` alone said "nothing to update" though a
  flag was passed; it now says `--direction` alone changes nothing and lists
  the flags that do.
- `docs search` missed field names that the docs write with an escaped
  underscore, such as `auth\_id`.
- `sip test` warned about a SIP SRV record that names the host itself on
  the port tested, where SRV and DNS reach the same address.
- `voice streams test` on a `wss://` URL that reaches a server without TLS
  showed only a scheme error; it now says to use `ws://` for a local server.

## [1.3.0] - 2026-10-19

### Added

- `plivo account usage` shows what the account used and spent over a date
  window, from Plivo's usage summary: a row per period, product, type,
  country and direction, then other charges (number rentals, lookups, fees,
  taxes), then the total spend. Narrow it with `--product`, `--direction`,
  `--country`, `--subaccount`, `--hangup-cause` and `--error-code`, and set
  the row period with `--granularity`. `--since` and `--until` are UTC dates,
  and `--until` is exclusive: `--until 2026-11-01` ends with October 31.
  `--all` reads every page; the totals come with the first page and cover the
  whole window.
- Run inside Claude Code, Cursor or Codex, `plivo login` offers once per
  machine to install the Plivo skills where that agent reads them, unless
  current copies are there already. Without a terminal to ask on, it prints
  the install command instead. `--yes` installs them without asking, and
  `--quiet` skips the offer.
- `skill install --agent codex` installs into `~/.agents/skills`, where Codex
  reads skills. `--agent claude` is the default, `~/.claude/skills`, which
  Claude Code and Cursor read.
- `skill list --project` shows the skills installed in the git repository
  you are in.
- The CLI skill gains a "pick the right command" list, and sends spend
  questions to `account usage` instead of adding up call or message records.

### Changed

- Routing an India (+91) number with `numbers update --app-id|--trunk-id` is
  refused when the number has no KYC (compliance application) attached. It
  used to go ahead with a warning. The error links the console page where
  KYC is filed and lists the steps as CLI commands. `sip connect plan` fails
  its compliance check the same way. `--force` still skips the check, and
  Plivo still enforces KYC.

## [1.2.1] - 2026-10-17

### Added

- `voice calls get --live` reads a call that is still in progress. Without
  it, `get` reads the call record, which is written when the call ends.
- `sip test` warns when a host given without a port has a SIP SRV record,
  and names the target to test with `--uri`. It still probes the host
  itself: Plivo's docs don't say calls follow SRV.
- `numbers update --trunk-id` warns when the trunk is disabled.

### Changed

- A network failure is `NETWORK_ERROR` (refused, DNS, cut off) or
  `UPSTREAM_TIMEOUT`, both exit 3; they used to exit 1 as a usage mistake.
  Only a GET is marked `retryable`: after a failed write, check before
  sending it again.
- The HTTP status decides the error code. An ID or name inside an error
  message (a UUID containing "2fa", say) no longer turns a 404 into an auth
  error.
- With `-o json`, about 50 action commands print a result on stdout:
  hangups, transfers, play/speak/DTMF, stream and recording stops,
  conference and multiparty actions, number release and update, application,
  endpoint and subaccount updates and deletes, and agent operations. It is
  the API's response, or the ID and what was done, such as
  `{"data": {"call_uuid": "<id>", "hung_up": true}}`. They used to print
  only a line on stderr.
- Deletes, hangups and kicks preview with `--dry-run` alone, like the spend
  commands; an in-use SIP delete previews with `--dry-run --force`. They
  used to refuse `--dry-run` without `--yes`.
- Refused before any request, each where the API would reject or ignore it:
  no `--name` on `sip uris|trunks|ip-acl create`; a SIP credential username
  that isn't 5 to 20 letters and digits, or a password that isn't 5 to 20
  characters with at least one of `~!@#$%^&*()_+`; IPv6 in SIP URIs and IP
  access control lists; a SIP URI, credential or IP ACL ID that isn't a
  UUID; a malformed number in `numbers update` and in
  `sip calls list --from-number|--to-number`; trunk flags that don't fit the
  direction, and a bad `--status`; an `--until` not after `--since`; and
  `--from`/`--to` on `messaging sms|mms|whatsapp list`, which the Message API
  doesn't filter on (the error shows a `--query` that does).
- `voice streams test` signs its WebSocket upgrade like Plivo signs a stream
  (`X-Plivo-Signature-V3`) when you are logged in, so an endpoint that checks
  the signature accepts it. A 401 or 403 on the upgrade is now
  `AUTH_FORBIDDEN` (exit 2, was `NETWORK_ERROR` exit 3), and `-o json` adds
  `signed`.
- `skill install` keeps a SKILL.md you edited (one that matches no released
  version) unless you add `--force`, and renames a retired skill's file to
  `SKILL.md.retired` instead of deleting it.
- The feedback prompt never blocks a pipe, stays off while telemetry or
  feedback sending is off, and its off switches take `0`, `false`, `off` or
  `no`. The bug-report scrubber also catches spaced and bare phone numbers,
  card numbers, IP addresses, subaccount IDs and SIP URIs.
- The SIP trunking, CLI and Voice XML skills run as guided conversations,
  like the audio-streaming skill, and say what changed in v1.2.1. The Voice
  XML skill's local test server serves only the folder you name.

### Fixed

- An upper-case SIP URI, credential or IP ACL ID skipped the in-use check on
  delete, so `--yes` deleted an object a trunk used, and the API deleted the
  trunk with it. IDs are now trimmed and lower-cased everywhere.
- `sip trunks update` dropped an inbound trunk's fallback URI on a rename,
  `--status` or `--secure`, because the API clears a field an update leaves
  out. It now sends the stored fallback again; `--fallback-uri ""` removes
  it.
- A `--query` that failed at run time exited 1 after a send, buy or create
  had already gone through, inviting a retry that duplicated it. It now
  prints the unfiltered result with a warning and exits 0.
- `sip:user:password@host` is refused. The password used to be stored with
  the URI, printed by reads and `--dry-run`, and sent by `sip test`.
- `diagnose -o json` (and piped) exited 3 on good answers with small format
  slips: an extra code block, an empty field, a confidence like
  "High (90%)".
- `ask` and `diagnose` ignored `--timeout` once the answer was streaming, so
  a stalled answer hung. A `--timeout` you pass now ends it with exit 3
  (`UPSTREAM_TIMEOUT`), and an `ask` answer cut off before its end exits 3.
- `voice streams forward` didn't notice its tunnel dying and left the app on
  a dead URL. It now restores the answer URL and exits 3, and `auto` falls
  back to localhost.run when ngrok can't start.
- `voice streams test` passed against an endpoint that closed early. A close
  before the stop frame now fails with the endpoint's close code and reason,
  and the `start` and `media` frames match Plivo's.
- `sip calls list --since` without `--until` searched only the 30 days after
  the start. It now runs to now.
- `--all` left `meta.next` set after reading every page; it is now null. A
  rate-limited page is retried for up to 61 seconds (the Message API allows
  20 requests a minute and sends no Retry-After); if it still fails, the
  rows read so far print with `meta.truncated: true` and exit 4.
- `-o jsonl` and `-o csv` gave one record holding the whole response for
  compliance, 10DLC brand and campaign, and conference lists. They now give
  one per row.
- CSV cells a spreadsheet would run as a formula are neutralised (`+E.164`
  numbers and negative numbers are kept), and `--query` keeps the response's
  key order.
- `sip calls diagnose` reported a failed read as "call not found", and the
  India compliance check showed KYC steps for any failed read.
- SIP URI and credential auth updates failed under `--dry-run`, checked a
  missing username against the flags instead of what is sent, and accepted
  contradictory auth flags.
- `sips:` URIs with `--platform` got the guide's 5060/TCP values instead of
  its TLS ones.
- `upgrade` told a script install inside a Homebrew bin folder to use
  `brew upgrade`; only a binary in a Homebrew Cellar is told that now.
- `--schema` showed flags that a command requires by its own check as
  optional.
- `powerpacks list` and `get` failed to decode `number_priority`.
- The `sip ip-acl create` example and `--ip` hints used addresses the API
  rejects.

## [1.2.0] - 2026-10-15

### Added

- `-o jsonl` (one record per line), `-o yaml` and `-o csv` on every command,
  and `--query '<JMESPath>'` to pick fields, such as
  `--query 'data.objects[].number'` (it implies `-o json`). `plivo api` keeps
  its own `--query key=value` for URL parameters.
- `plivo --map` prints every command with its arguments and flags as JSON, and
  `--schema` on a command describes just that one, with the response fields
  the CLI reads. Neither needs a login.
- `plivo open` opens the console or docs page for `console`, `calls`,
  `call <call_uuid>`, `sip-call <call_uuid>`, `numbers` or `docs [path]`. It
  prints the URL first; `--dry-run` only prints it.
- `--all` on every paged list reads every page into one result. It stops at 100
  pages (2,000 rows at `--limit 20`) with a warning and `meta.truncated: true`,
  and can't be combined with `--offset`. `numbers search` doesn't take it.
- `--since` and `--until` on `voice calls list` and
  `messaging sms|mms|whatsapp list`, and `--from-date`/`--to-date` as the same
  flags there and on `sip calls list`. Times are UTC, a bare `--until` date
  includes that day, and `--until` needs `--since`. Voice calls without
  `--since` are the last 7 days. A voice or message range starting more than 90
  days back, or a voice range over 31 days, is refused before any request with
  what to run instead.
- `plivo sip test --uri` checks from your machine that a SIP URI answers before
  a call goes to it: DNS, then a TCP or TLS connect (certificate verified,
  expiry shown) or one SIP OPTIONS over UDP. It never sends an INVITE and needs
  no login. Exit 0 when reachable, 3 when not; a silent UDP port reports
  `unknown` and also exits 3.
- `plivo sip calls insights <call_uuid>` shows the call quality Plivo measured:
  round-trip time, jitter, packet loss, post-dial delay and the quality score.
  `sip calls get` and `insights` also end with which side hung up (Plivo's
  cause, code and source). No API returns the platform's final SIP response, so
  that line reads "not available".
- `--platform livekit|elevenlabs|retell|vapi` on `sip uris create` fills in the
  host, port and transport from Plivo's integration guide, and on
  `sip ip-acl create` (Vapi) the published IPs. On `sip trunks create` it only
  checks the trunk against the guide. Flags you pass win. A preset never turns
  on `--secure`, which is billed per minute: the CLI prints
  `recommended: --secure` where the guide uses it. `sip uris create` also takes
  `--transport`.
- `plivo sip connect plan --number <n> --platform <p>` prints every step to
  connect a number to a voice-agent platform: the URI, the credential or IP
  list, both trunks and the `numbers update` that routes the number, each
  ending in `--dry-run`, then the platform-side setup. It checks the number
  first (on this account, voice enabled and, for +91, the compliance check and
  the platform's India support: Vapi is refused) and changes nothing. A failed
  check exits non-zero; with `-o json` it prints only the error, with the
  checks so far in `error.context.checks`.
- `numbers buy --compliance-application-id` attaches a specific compliance
  application: needed for accounts that keep one per customer, and for India
  numbers when Plivo has none to attach by itself. A malformed id is refused
  before any request.
- `voice streams test` reports `latency_ms`, `first_response_ms`,
  `play_audio_frames` and `warnings`, and `--expect-audio` exits 1 when the
  endpoint sends no audio back, so it can gate a CI job.
- `plivo skill install --project` installs skills into the current git
  repository for everyone who clones it; a copy that differs from the bundled
  one is kept unless you add `--force`. `plivo skill update` brings installed
  skills (home and repository) up to the version in your binary, keeps copies
  you edited unless you add `--force`, reports any retired skill still
  installed with the command that removes it, and writes nothing under
  `--dry-run`.
- `plivo feedback --bug` sends a bug report: your comment plus the last failed
  command. The CLI now keeps that command's path, exit code, error code, request
  id, CLI version and OS in `~/.plivo/last-error.json`, never its arguments or
  message. The report is printed exactly as it will be sent and you confirm it
  (`--yes` without a terminal, `--dry-run` to only print). If sending fails you
  get a prefilled GitHub issue link.

### Changed

- `numbers update --app-id|--trunk-id` on a +91 number checks its compliance
  application first. The update is refused when the attached application isn't
  `accepted` or can't be read, and goes ahead with a warning when none is
  attached. A number that isn't on the account is refused with a
  `plivo numbers list` hint. `--dry-run` runs the same check.
- `sip trunks|uris|credentials|ip-acl delete` check every dependent. The old
  check stopped at 200 trunks or 400 numbers and let the delete through when a
  read failed, which could delete live routing. Now every page is read (under
  `--dry-run` too), a check that can't finish stops with the read's own exit
  code (2, 3 or 4), and an object that something depends on is refused with
  exit 5 unless you add `--force` to `--yes`.
- `diagnose` (voice calls, SIP calls and messaging) prints one result when the
  output is JSON (`-o json`, or piped): `what_happened`, `likely_cause`,
  `timeline`, `next_steps`, `hangup_cause_code`, `hangup_source`, `confidence`
  and `answer`. The event stream is now `-o jsonl`, so a script that reads
  events needs that flag. Its call lookup also runs under `--dry-run`.
- `diagnose` exits 3 when the analysis fails, escalates or stops early. It used
  to exit 0 in `-o json`, on messaging, on a cut-off stream, and when the
  assistant said in prose it could not finish. `ask -o json` also exits 3 on an
  error event.
- `--limit` is held to 1-20 and `--offset` to 0 or more on every paged list;
  anything else is refused before any request. Lists used to disagree: some
  clamped, some failed with a 400, some returned more.
- A filter value a list doesn't accept (`--direction`, `--status`, `--type`,
  `--services` and so on) is refused with the allowed values, where it used to
  return an empty list. Toll-free `IN_REVIEW` and Verify `pending` are not
  statuses the API has, so they are refused too.
- `sip ip-acl create|update` refuse an `--ip` that isn't one address or CIDR
  range (a comma-separated list included: repeat `--ip`).
  `sip uris create|update` refuse a `--uri` with a space, a bad port, an
  unknown or repeated transport, an empty `;param`, a malformed host,
  `user@host` without `sip:`, or `sips:` with `transport=udp`. All of these
  used to be sent. `agents list --all` with `--offset` is refused too.
- A mistyped subcommand or a stray argument fails with `BAD_INPUT` (exit 1) and
  a suggestion. `plivo sip trunks diagnose --help` used to print the trunks help
  and exit 0, and `plivo sip trunks list bogus` listed trunks.
- API errors from typed commands carry the upstream response in
  `context.upstream` as `{status, body}`, the shape `plivo api` already used.
- `voice streams test` sends `stop` before it closes (with `--bidirectional` it
  used to drop the connection first) and exits 3 on the first failed write
  instead of tolerating up to five.
- Every request carries `Client-Type: cli` and `Client-Version` headers next to
  the `X-Plivo-CLI-*` ones, so Plivo can tell CLI traffic apart and see it by
  version. They name the client, not you, and go out even with telemetry off.
- The audio-streaming skill now runs one guided flow for new and existing
  users: it checks credit, KYC and the number, builds an echo bot or Pipecat's
  OpenAI bot or reuses the user's own bot, exposes it through ngrok or
  Cloudflare Tunnel, creates an `audio-stream-<bot>-<n>` application, links
  the number and places a test call.
- The bundled skills cover the new commands, each marked `(v1.2.0+)`, and the
  audio-streaming skill regains content the v1.1.3 trim dropped.
- Built with Go 1.26.9, which fixes advisories in `net/http`, `net/textproto`
  and `crypto/tls`.

### Fixed

- `voice recordings list --from-time/--to-time` filtered nothing: they were
  sent as parameters the Recording API ignores, so the list always showed the
  last 7 days. The list now takes `--since`/`--until` (and
  `--from-date`/`--to-date`) on when a recording was added, at most 31 days per
  request. The old names still work, deprecated, under the same rules: a time
  the CLI can read, at most 31 days, and an end needs a start, so a call that
  used to list unfiltered rows can now be refused.
- `-o json` error messages are readable: SIP Trunking answers
  `{"Error": "..."}`, which the CLI missed, so `message` held the whole body as
  escaped JSON. Other shapes (`error.message`, `detail`, per-field `errors`) are
  read too.
- `numbers compliance list -o table` printed only its header and
  `numbers compliance get` printed blank fields; both now show the data.
  `-o json` was fine.
- Empty lists print `[]` in `-o json`; the SIP IP ACL list sent `null`.
- `plivo feedback --dry-run` posted the feedback anyway; it now prints the
  request and sends nothing. `plivo feedback -y` failed with an unknown flag.
- `plivo voice streams forward` no longer says "All cleaned up" and exits 0
  when it can't put the app's answer URL back. It exits non-zero, and the
  restore command it prints now sets the answer method back too.

### Removed

- The `first-agent` skill: the audio-streaming flow replaces it. Installing
  audio-streaming into the default skills folder (`plivo skill install` or
  `skills.sh`) removes the `plivo-first-agent` skill that v1.1.3 put there.

## [1.1.3] - 2026-10-01

### Added

- `plivo skill install first-agent` installs a new skill that walks a new
  user to a first AI voice agent on a real call: login, a number, an
  application, an echo bot, then an OpenAI bot. It needs this release, since
  earlier releases cannot carry the call (see Fixed).
- `plivo login` can now finish when the browser can't reach the terminal
  (SSH, WSL, containers, VMs): while it waits, paste the callback URL from the
  browser's address bar. It goes through the same state check as the
  redirect, and the PKCE verifier is never shown to the browser. A host on a
  different network from the browser still can't log in this way.

### Changed

- The bundled agent skills are rewritten and much smaller: the four existing
  skills drop by about 70% (roughly 85k to 26k tokens), so they take far less
  of an agent's context when they load. Long reference tables now point at
  the matching docs page (`plivo docs show <path>`) instead of copying it, and
  the skills warn again before commands that reroute a live number or delete
  or change a SIP trunk or URI.
- `voice multiparty create` is hidden and now fails fast with guidance. Plivo
  has no API to create a MultiPartyCall; one starts when its first participant
  is added (`voice multiparty participant add <name> ...`). The command used
  to send a request that always failed with 405.
- Updated `golang.org/x/sys` to v0.48.0 and `golang.org/x/term` to v0.46.0.

### Fixed

- `voice streams forward` can now carry a live call. It checked Plivo's
  WebSocket signature against the `wss://` URL instead of the `http://` URL
  Plivo signs, so every stream was refused with a 403, and its answer XML
  lacked `keepCallAlive="true"`, so the call hung up as the stream started.
  Closing the terminal now also restores the application's answer URL.
- Strict skill loaders such as `npx skills` skipped the audio-streaming and
  SIP trunking skills because their frontmatter was invalid YAML; every
  bundled skill now loads.
- JSON output no longer escapes `<`, `>` and `&` (for example in hints such
  as `participant add <name>`, and in URLs).
- `plivo docs show` no longer cuts a page short at a `# ` comment inside a
  code sample, and those comments no longer show up as separate pages in
  `plivo docs search`.
- Answering `n` at the `plivo feedback` submit prompt now exits 0 with
  "Cancelled, nothing sent." instead of reporting an input error.
- `plivo feedback` on Windows names the right end-of-input key, and control
  characters are stripped from the text.

## [1.1.2] - 2026-09-22

### Changed

- `PLIVO_AUTH_ID` / `PLIVO_AUTH_TOKEN` are no longer read. `plivo login`
  (browser OAuth/PKCE) is now the only way a credential enters the CLI, and
  credentials resolve `--profile` then active profile. The env vars previously
  outranked a stored profile, so a long-lived `auth_token` pasted into a shell
  profile or held as a CI secret bypassed the PKCE handshake entirely. **If you
  authenticate a headless host or CI job by exporting those two variables, it
  will stop working on upgrade** — that machine now needs a profile logged in on
  it beforehand. There is no headless alternative; `plivo login` needs a browser.
- A rejected profile's hint pointed at `plivo login --profile <name>`, which
  only *selects* a profile and does not name one at login, so following it
  changed nothing. It now says `--name`.

## [1.1.1] - 2026-09-19

### Fixed

- `sip * delete` ran its dependency check only when refusing. With `--yes` there
  was no pre-flight read at all, so a delete that detached other objects printed
  nothing. Deleting an in-use URI **cascade-deletes the trunks pointing at it**,
  which is exactly the case the check exists to surface. The read now always
  runs; `--yes` skips the confirmation only.
- `sip trunks update` 400'd on every flag except `--status` and `--secure`: the
  API requires `trunk_direction` on each update and the CLI never sent it. It is
  now read from the trunk, with `--direction` as an override.
- `sip calls diagnose` exited 0 when the assistant failed to analyse the call,
  so a script could not tell success from failure. It now exits non-zero when
  the turn ends in an escalation rather than an answer.
- `diagnose` told terminal users to reload the Plivo Console, and filed support
  tickets on its own initiative. Both are now ruled out in the request.
- `-o json` was ignored by every `update` and `delete`: stdout was empty, prose
  went to stderr and the exit code was 0, which a jq pipeline reads as success
  with no data.
- `sip trunks create -o json` omitted `trunk_domain`, the one value a customer
  pastes into their platform. Table mode read it back; JSON did not.
- `sip credentials update` presented `--password-stdin` as optional, but the API
  rewrites the password on every update, so an update without one blanks it.
  The flag is now required.
- `sip uris create` took `--password` on the command line, where it lands in
  shell history, `ps` output and CI logs. Passwords are stdin-only, matching
  credentials, and a URI password can now be rotated on update. Rotation also
  restates `authentication_needed` and the stored username, which the API
  demands alongside a password and which made rotation impossible on the wire.
- `numbers update --trunk-id` skipped the outbound-trunk check under `--dry-run`,
  so the preview showed a request the real run refuses. Pre-flight reads now run
  under `--dry-run`; it suppresses writes, and a GET is not a write.

## [1.1.0] - 2026-09-18

### Added

- `plivo sip` — SIP Trunking was the only Plivo product with no CLI surface at
  all. Typed CRUD over trunks, origination URIs, credentials and IP access
  control lists, plus reading trunk CDRs and `sip calls diagnose`.
- `numbers update --trunk-id` routes a number to an inbound trunk. The API takes
  a trunk in `app_id`, so until now you had to know a trunk goes in a flag named
  after applications. An outbound trunk is refused: a number attached to one
  quietly stops answering.
- Credential passwords are read from stdin only. There is no `--password` flag,
  because an argument lands in shell history, `ps` output and CI logs.
- Deleting a URI, credential or IP ACL first names every trunk pointing at it,
  and deleting a trunk reports how many numbers it would detach.
- **Known limitation:** `sip calls diagnose` needs server-side support that is
  not live yet, so it currently reports that the call could not be retrieved.
  Everything else under `plivo sip` works today; use `sip calls get` for the
  hangup cause, durations and SIP details in the meantime.
- `sip calls list` filters cover exactly what the API accepts, so a flag that
  would 400 upstream does not exist. `--limit` is bounded and `--since`/`--until`
  are parsed locally, and `--until` widens a bare date to the end of that day so
  the day you name is included.

### Fixed

- The bundled CLI skill said `plivo agents` was "coming soon; no subcommands
  yet". It has a full surface — list, get, create, update, publish, pause,
  resume, delete, plus the node catalogue and run history — so an assistant
  reading the skill would decline to use commands that work. Documented.
- The bundled CLI skill claimed `plivo sms send` is equivalent to
  `plivo messaging sms send`. The alias replaces the group name only, so
  `plivo sms send` is not a command and exits 1.
- The bundled CLI skill pinned itself to "plivo-cli v0.3.0", four releases
  behind. It now points at `plivo skill list`, which reports drift directly,
  instead of naming a version that goes stale every release.
- The README and `docs/errors.md` still used the pre-v0.3.0 `.data[]` shape in
  jq examples, which is a hard jq error against the current envelope, not a
  near miss. The regression guard for this existed but only ever read the
  skill file; it now covers every doc in the repo, including the multi-line
  capture-then-filter form it previously could not see.
- Dead documentation links: the cosign install page, and the `<Conference>`
  XML page referenced twice by the Voice XML skill.
- The CLI skill's top-level command map still listed `agent` as "coming soon"
  and omitted `config`, `docs`, and `skill` — including `plivo skill`, which
  is how the skill is installed. The map is now checked against the real
  command tree, and the repo-wide doc check reads git's file list rather than
  walking the filesystem, which reported a stale nested checkout as a defect.



- Cancelling sign-in in the browser now ends `plivo login` immediately. The
  Cancel button only closed the browser tab, so the CLI kept listening and
  failed five minutes later with a timeout telling the user to go and approve
  the thing they had just refused. An `error` in the loopback callback is now
  handled; previously it fell through to "missing code in callback URL".

### Security

- `voice streams forward` now validates Plivo's V3 signature on `/answer` and
  on the `/ws` upgrade (SA-01). Both were reachable by anyone who learned the
  tunnel URL, and after any successful upgrade the CLI dialled `--to` and
  forwarded frames both ways, so an unauthenticated caller could drive the
  local handler and read its replies. Origin checking does not help: a
  non-browser caller simply omits `Origin`.
- Verification uses the public tunnel URL rather than the request's `Host`,
  which is the local listener once the request has come through the tunnel.
- `--insecure-skip-signature` restores the old behaviour deliberately.
- The localhost.run SSH fallback now verifies the tunnel host (SA-02). It ran
  with `StrictHostKeyChecking=no` and `UserKnownHostsFile=/dev/null`, so it
  accepted any server without authenticating it and discarded the user's
  stored trust. The justification in the code reasoned about confidentiality
  ("nothing secret in the tunnel") and missed integrity: the server's output
  supplies the URL the CLI writes into the application's `answer_url`, so an
  impersonator redirects live call handling.
- Uses `accept-new` against a dedicated `~/.plivo/known_hosts_tunnel`: an
  unknown host is recorded once, a changed key is refused. An attacker now has
  to be present at the first connection rather than at any connection.
- This narrows SA-02 rather than closing it. localhost.run publishes no
  fingerprint to pin, and re-reading the key on each run would just re-learn it
  from the party being authenticated. First use prints that the provider's
  identity cannot be checked and points at ngrok, whose client authenticates
  its own service.
- Credentials no longer appear in `--dry-run` or `--log-level debug` output
  (SA-05). Both printed the request body verbatim, so
  `voice endpoints create --password ...` put the SIP password in the
  terminal, and from there into terminal recordings, CI logs, support
  attachments and agent transcripts. A shared recursive redactor now covers
  every path that prints a body, at any nesting depth, for JSON and
  urlencoded forms.
- Feedback redaction no longer depends on where a token's digits fall
  (SA-06). The pattern required 30-80 characters *after* a prefix proving both
  character classes were present, so a 40-character token whose only digit sat
  near the end needed 60+ characters to match and reached the collector
  intact. Length and character classes are now checked independently.
- ngrok tunnel discovery is now bound to the tunnel we actually started
  (SA-04). It returned the first HTTPS tunnel advertised on
  127.0.0.1:4040, but that port belongs to whichever ngrok started first, so
  an unrelated instance could hand us its URL, which is then written into the
  Plivo application's `answer_url` and routes the account's calls to a tunnel
  we do not own.
- The tunnel must now forward to the port we requested, and polling aborts if
  our own ngrok exits rather than waiting out the timeout against somebody
  else's.
- Terminal control sequences in API-provided text are now neutralised before
  they reach human output (SA-07). A backend storing hostile text in an agent
  name, alias or caller ID could repaint the terminal, hide or fake output, or
  drive sequences some terminals act on. Applies to tables, key-value output
  and the plain error renderer. Printable text, including every non-ASCII
  script, is untouched; only C0 controls and DEL are escaped, and tab and
  newline are kept because the renderers use them for layout.
- Saving credentials now tightens permissions that already exist (SA-09).
  `MkdirAll` and `OpenFile` only apply their mode when they create, so a
  `~/.plivo` left at 0755 or a `config.toml` left at 0644 kept those modes and
  the auth token was written into a file other local users could read.
- The config is now written to a fresh 0600 temp file and renamed into place.
  A new file cannot inherit a permissive mode, and the replace is atomic, so
  an interrupted save can no longer leave a half-written config holding a
  partial token.
- Release signature verification no longer fails open (SA-03). Every failure
  path returned a nil error, so a signature that could not be downloaded, or
  assets that were simply absent, meant "install anyway". A checksum proves the
  binary matches its manifest, not who published either, so an attacker able to
  serve both only had to break the signature fetch to remove the signer check.
- Releases from v0.3.0 onward must now carry a verifiable signature. That
  boundary was described in comments but never enforced, so a brand-new release
  with its signature assets removed verified as "skipped" and installed.
  Genuinely older releases still install on the checksum alone.
- Missing assets, download failures and staging errors are fatal on a release
  that must be signed, in `plivo upgrade`, `install.sh` and `install.ps1`.
  `PLIVO_ALLOW_UNSIGNED=1` overrides deliberately.
- cosign not being installed stays a warning rather than an error. An attacker
  cannot uninstall the user's cosign, so it is not a path they control, and
  blocking upgrades over a tool the user never installed would cost more than
  it buys.
- Go toolchain baseline moved from 1.26.3 to 1.26.8 (SA-08). Every workflow
  pins its toolchain with `go-version-file: go.mod`, so the stale `go`
  directive was the build baseline, and the audit found symbol-level paths to
  eight standard-library advisories from it.
- CI now runs `govulncheck` over both the public and internal builds, so the
  baseline cannot drift unnoticed again. Nothing was watching it before.

## [1.0.1] - 2026-09-08

### Added

- Three product skills are now bundled in the binary, alongside the CLI
  skill: `plivo skill install audio-streaming | sip-trunking | voice-xml`.
  They cover connecting a WebSocket voice bot with `<Stream>`, connecting an
  AI voice platform over SIP trunking, and writing Voice XML. Embedded, so
  they install with no network.
- `plivo skill list` shows every bundled skill, where it installs, and
  whether the copy on disk still matches this binary. A skill written by an
  older binary reports `installed (differs from bundled)`; re-running
  `skill install` refreshes it.
- `install.sh` accepts `--version` and `--dir`, which work through a pipe:
  `curl -fsSL … | bash -s -- --version v1.0.1`. `PLIVO_CLI_VERSION` could
  not be used as documented — in `PLIVO_CLI_VERSION=x curl … | bash` the
  variable is set on curl, not on the bash running the script, so it was
  silently ignored and you got the latest release instead.

### Changed

- The CX agents skill is no longer offered. Its files stay in the repo but
  nothing imports them, so the content is not in the binary and
  `skill install all` does not write it.

### Fixed

- A 401 that is not about your credentials no longer tells you to log in
  again. When the server cannot resolve an account's region, re-running
  `plivo login` cannot help, and the old hint sent people through repeated
  logouts and reinstalls while their credential was valid the whole time.
- `plivo --help` listed credential precedence with the active profile above
  the environment variables. Environment variables have won since v0.3.0;
  the text had been wrong for three releases.
- The `plivo api` examples included `GET /Account/`, which expands to
  `/v1/Account/<auth_id>/Account/` and 404s. Published documentation had
  copied that example from this help text.
- `plivo auth token` (internal builds) pointed at `plivo contacto login`, a
  command that exists in no build, for a session nothing can create.
- The permission-denied path in `install.sh` suggested the same
  `VAR=… curl | bash` form that does not work.

## [1.0.0] - 2026-09-03

First stable release. The command grammar, JSON envelope, exit codes and
config layout are now considered stable; breaking changes to them will come
with a major version bump.

### Added

- `plivo agents` — manage AI agent flows against the public Agents API:
  `create`, `get`, `list`, `update`, `delete`, the `publish`/`pause`/`resume`
  lifecycle verbs, plus `agents runs` for executions and `agents nodes` for
  the node catalogue. `--all` auto-paginates `agents list` and
  `agents runs list`, and is registered only on the commands that implement
  it rather than globally.
- Multi-organization login. `plivo login` now names the saved profile after
  the organization instead of always `default`, so authorizing a second
  organization no longer overwrites the first. `-n/--name` still overrides,
  re-authorizing the same organization updates it in place, and a different
  organization gets its own profile rather than clobbering one. `plivo auth
  list` shows the organization per profile.
- `plivo ask` sends a client-minted conversation id, so the turns of one
  conversation group together instead of appearing unrelated.

### Fixed

- `plivo ask` no longer treats a handful of event names as stream
  terminators that the server does not send; they are retained as
  forward-compatible no-ops and documented as such.

## [0.4.1] - 2026-09-02

### Fixed

- The agent skill file taught the retired JSON shape. Three of its own
  examples still used `.data[]` for list commands, which v0.3.0 moved to
  `.data.objects[]` — the same file that documents the change. An agent
  installing the skill and copying an example got
  `Cannot index string with string "number"`. A test now runs the file's
  examples, so this cannot ship again.
- `--explain` was a global flag that only 7 commands implemented, so on the
  other 165 it was silently ignored — the same defect that got `--all`
  removed in v0.3.0. It is now registered only on the commands that support
  it (`api`, `applications create`, `auth whoami`, `calls make`,
  `messaging send`, `numbers buy`, `numbers release`); elsewhere it returns
  `unknown flag: --explain` instead of pretending.

### Added

- The skill file now points at the three product skills
  (`plivo-audio-streaming`, `plivo-sip-trunking`, `plivo-voice-xml`), which
  an agent installing the CLI skill previously had no way to discover.

## [0.4.0] - 2026-08-31

### Added

- `voice streams forward` no longer needs ngrok. It defaults to
  **localhost.run** over ssh — no install, no account, nothing to sign up for —
  and uses ngrok instead when it is already on PATH. `--tunnel auto | ngrok |
  localhost.run` forces a choice.
- Release provenance. `SHA256SUMS` is now signed with cosign keyless, and
  `install.sh`, `install.ps1` and `plivo upgrade` all verify that signature when
  `cosign` is available — pinning the signer identity and OIDC issuer, without
  which any Sigstore identity would produce a passing check. Unsigned releases
  and machines without cosign still install; a signature that is present and
  fails is fatal.

- `plivo docs` — read the documentation from the terminal. `docs search
  <keywords>` full-text searches every page (a page must contain all the
  keywords, ranked by frequency), `docs list` shows the index, and
  `docs show <path-or-title>` prints one page. Backed by the docs site's own
  `llms.txt` / `llms-full.txt` exports, so it needs **no credentials** and works
  in a bare container. The full text is cached under `~/.plivo/cache` for a day;
  `--refresh` re-fetches, and a stale cache is served if the network is down.

### Fixed

- **`voice streams` emitted the wrong audio contract.** The `<Stream>` XML
  carried `contentType` and `sampleRate` as two attributes; the rate belongs
  inside `contentType` (`audio/x-mulaw;rate=8000`) and there is no `sampleRate`
  attribute. The l16 MIME type was also wrong — `audio/x-l16`, not `audio/l16`.
  Separately, `streams test --codec l16` announced 16-bit PCM but generated
  mu-law bytes at half the expected frame size, so the pre-flight passed while
  the endpoint received noise. Both spellings and the audio generator now come
  from one place, and an unsupported codec/rate pair is rejected up front —
  there is no mu-law 16kHz stream.
- **An unknown subcommand exited 0.** `plivo voice streams bogustypo` printed
  help and reported success; the same hole existed on 35 command groups. Cobra
  only rejects an unrecognized subcommand for the true root, so every parent
  command that hosts only subcommands silently short-circuited to help. A bare
  group invocation still prints help and exits 0.
- `-o json` is now honoured by `voice streams test`, `voice streams forward`
  and `upgrade`, which previously always printed prose. Each emits a single
  machine-readable summary of the run, and progress output is suppressed so
  stdout stays parseable.
- `make sign-release` failed outright against cosign 3.x, which defaults to a
  bundle format requiring `--bundle`. The signing path had never been executed
  end to end.

## [0.3.0] - 2026-08-28

### Changed

- **BREAKING: `-o json` now returns the API response as-is.** Previously the
  typed structs were re-marshalled, which silently dropped every field the CLI
  did not have a tag for — a `/Number/` row has 32 fields and only 16 survived.
  For list commands `data` therefore changes from an array to the full response
  object:

  ```
  before   {"data": [ {...} ], "meta": {...}}
  after    {"data": {"api_id": "...", "meta": {...}, "objects": [ {...} ]}}
  ```

  Scripts reading `data[0]` need `data.objects[0]`. Single-resource commands
  keep the same shape and simply gain the missing fields. Table output is
  unchanged.
- **BREAKING: `--all` removed.** It was accepted on every command and did
  nothing, while being documented as "auto-paginate through all pages". Real
  pagination will come back as its own change rather than as a flag that lies.
- **Credentials: `PLIVO_AUTH_ID` / `PLIVO_AUTH_TOKEN` now beat a stored
  profile.** Previously the active profile won, so exported credentials were
  silently ignored whenever any profile existed — including one holding a stale
  token. An explicit `--profile` still wins over the environment. This matches
  the aws, stripe and twilio CLIs.
- `diagnose` now fails fast with `RESOURCE_NOT_FOUND` when the call or message
  id is not on the account, instead of handing an unknown id to the assistant
  (which could not tell "does not exist" from "lookup failed", and raised a
  support ticket either way).

### Added

- `plivo config telemetry on|off|status` (plus generic `plivo config
  get/set`) — turn off the identity headers (email, auth ID, region, AOM
  UUID) sent on CLI requests, persisted in `~/.plivo/config.toml`.
  `PLIVO_CLI_TELEMETRY=0` does the same for a single shell session or CI
  job, and wins over the config file. Version/OS/arch metadata is
  unaffected — the server needs it for the upgrade nudge.
- `--media-url` on `messaging mms send`, repeatable, for attaching media.
- `plivo ask` shows a working spinner so long runs do not look frozen.

### Fixed

- `voice recordings list` crashed on every call: `recording_duration_ms` is a
  decimal string upstream but was typed as an integer, so the response never
  decoded. The command had never worked against the live API.
- `messaging sms tollfree list/get/create` hit `TollFreeVerification`, but the
  API serves `TollfreeVerification`. Every call 404'd.
- `voice streams forward` now discloses its blast radius before you confirm: it
  rewrites the application's answer URL, so every number on that app forwards,
  not just `--number`. Its `--dry-run` also printed a blank preview.
- `plivo support` refuses with a clear message when the credentials carry no
  user identity, instead of sending an unscoped request.
- `ask -i` no longer refuses when stdout is piped.
- `--dst` help text rendered as `--dst <` because of a stray backtick.
- A rejected-credentials error blamed `PLIVO_AUTH_ID` / `PLIVO_AUTH_TOKEN` even
  when a stored profile supplied them. It now names the source actually used.

### Internal

- CI builds and runs the binary on Ubuntu, macOS and Windows, and exercises
  `install.sh` / `install.ps1` on each. Previously only the Linux build was
  ever executed, so the Windows and macOS artefacts shipped unrun.

## [0.2.0] - 2026-06-17

### Added

- `plivo ask -i` / `--interactive` — an interactive chat REPL on top of
  `plivo ask`. Each turn replays recent conversation as history so
  follow-ups keep context (a one-shot `ask` still sends none). Supports
  `/reset` to start fresh, `/help`, and `/exit` (or Ctrl-D); Ctrl-C
  cancels just the in-flight turn, not the REPL. History is capped to the
  most recent turns, and an optional message seeds the first turn.
  Single-shot behaviour is unchanged.
- `plivo voice streams test` and `plivo voice streams forward` — local-dev
  workflow for WebSocket-based call audio. `test` pre-flights a customer
  WS endpoint with synthetic audio frames (no Plivo backend involved);
  `forward` saves an app's `answer_url`, spins up an ngrok tunnel + local
  HTTP/WS server, points the app at the tunnel, bridges incoming call
  audio to the user's local WebSocket handler, and restores the original
  `answer_url` on Ctrl+C (`--keep` to skip restore).
- `plivo feedback` ships events to PostHog via the new hodor route
  `POST /v1/accounts/cli/feedback`. Captures rating + sanitised comment +
  identity (account_id / email / region / aom_uuid) so feedback joins the
  same Persons as `cli.request` events in PostHog. Custom collector still
  supported via `PLIVO_FEEDBACK_ENDPOINT`. Opt out of all submission with
  `PLIVO_FEEDBACK_TELEMETRY=0`.
- Post-success **feedback auto-prompt** — once per 24h on an interactive
  TTY, the CLI asks `Got 30s to rate the CLI? [y/N]` after a successful
  command. State persists in `~/.plivo/feedback-state.json`. Opt out with
  `PLIVO_FEEDBACK_PROMPT=0` (separate knob from `PLIVO_FEEDBACK_TELEMETRY`
  so users can keep manual `plivo feedback` working while silencing the
  prompt).
- `cli-skill/` — Claude Code skill files at the repo root (`SKILL.md`
  with the full command reference + safety knobs + install + upgrade
  guidance). Auto-triggers when users mention Plivo / Contacto / Vibe /
  PHLO. Install locally with
  `ln -s "$(pwd)/cli-skill" ~/.claude/skills/plivo-cli`.
- **Per-user analytics attribution** — every request ships
  `X-Plivo-CLI-Email`, `X-Plivo-CLI-Auth-ID`, `X-Plivo-CLI-Region`, and
  `X-Plivo-CLI-AOM-UUID` (when the active profile has them populated).
  Hodor lifts these into PostHog `cli.request` + `cli.feedback` events so
  dashboards can filter per-human within an org — `auth_id` alone is
  org-level (multiple humans share it).
- Profile now persists `email`, `name`, `aom_uuid`, and `region`
  alongside `auth_id`. Captured at login time from hodor's PKCE response
  or the email/password response. Sent on every request so analytics
  stays per-human without an extra round-trip per command.
- `plivo login` interactive picker → `plivo login` directly opens the
  browser PKCE flow by default. `--manual` triggers the auth_id + token
  prompt explicitly; `--email` opens the email/password flow (internal
  builds only).
- `plivo ask "<query>"` + `plivo support` — talks to Plivo's
  customer-facing AI assistant (SSE streaming, Plivo Basic auth).
  `--call-uuid` adds voice-debug context. Ctrl-C cancels cleanly; `-o
  json` emits JSONL events for scripts and AI agents. `plivo support`
  lists past escalations.
- Three-segment command grammar: `plivo <service> <resource> <verb>`
  (e.g. `plivo voice calls list`, `plivo messaging sms send`,
  `plivo numbers search`).
- Cross-platform installers for macOS, Linux, and Windows (`install.sh`,
  `install.ps1`), with architecture auto-detection.
- `plivo agent` ships as a coming-soon stub in the public build.
- `numbers compliance` — the unified number-compliance API:
  requirements, application create/get/list/update/delete (with document
  uploads), and bulk number linking.

### Changed

- `plivo login` defaults to the browser PKCE flow (no flag needed). The
  earlier "auth_id + token paste" interactive default now requires
  explicit `--manual`. `--auth-id MA…` and `--auth-token-stdin` continue
  to work for CI scripts.
- `plivo --profile X feedback` now uses profile X's identity for the
  event, not the active profile (regression fix —
  `resolveAuthIDForFeedback` was ignoring `--profile`).
- Commands are grouped under service namespaces (`voice`, `messaging`,
  `numbers`, `verify`, `account`). The pre-grammar short forms (`plivo
  call list`, `plivo msg send`, …) continue to work as aliases.
- Messaging uses a per-channel form: `plivo messaging sms send` /
  `messaging whatsapp send` / `messaging mms send`. `sms` and `msg`
  remain aliases of `messaging`. Universal `plivo messaging get <uuid>`
  works across channels.

### Removed

- **Breaking:** `plivo login --email`, `--auth-id`, `--manual`,
  `--auth-token-stdin`, `--env`, and `--browser` flags. Browser PKCE is
  the only `plivo login` method on main. For headless / CI usage, set
  `PLIVO_AUTH_ID` + `PLIVO_AUTH_TOKEN` environment variables instead and
  skip `plivo login` entirely — every command picks credentials up from
  the environment.

  Migrating CI scripts:

      # before
      echo "$TOKEN" | plivo login --auth-id MA... --auth-token-stdin
      plivo voice calls list

      # after
      export PLIVO_AUTH_ID=MA...
      export PLIVO_AUTH_TOKEN=$TOKEN
      plivo voice calls list

- The two-option login picker introduced earlier this cycle — replaced
  by browser-default with the env-var fallback above.
- `auth_id_hash` field from the feedback event body — identity now
  travels via the `X-Plivo-CLI-Auth-ID` header so the server has the raw
  value for use as PostHog `distinct_id` (Persons stitch with
  `cli.request` events instead of splitting on hashed-vs-raw).
- `plivo auth login` — replaced by the unified `plivo login` (no
  aliases; hard cut). Profile management subcommands (`plivo auth
  list / use / remove / whoami`) stay.
- Legacy `account compliance` (the older `/ComplianceDocument/`
  endpoint), superseded by `numbers compliance`.

### Security

- `plivo upgrade` now verifies the downloaded binary against the
  release's `SHA256SUMS` before replacing the running executable. The
  previous TLS + size check was not an integrity check; the upgrade now
  fetches `SHA256SUMS`, hashes the temp file, and aborts on mismatch
  before the atomic replace (adds reusable `release.VerifyChecksum` +
  `AssetByName`).
- `install.ps1` (Windows) now verifies the downloaded `.exe` against
  `SHA256SUMS` before moving it into place, mirroring `install.sh`. It
  downloads the binary + checksums to a temp dir, compares via
  `Get-FileHash`, and only installs on a match.

[Unreleased]: https://github.com/plivo/plivo-cli/compare/v1.0.1...HEAD
[1.0.1]: https://github.com/plivo/plivo-cli/compare/v1.0.0...v1.0.1
[1.0.0]: https://github.com/plivo/plivo-cli/compare/v0.4.1...v1.0.0
[0.4.1]: https://github.com/plivo/plivo-cli/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/plivo/plivo-cli/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/plivo/plivo-cli/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/plivo/plivo-cli/releases/tag/v0.2.0
