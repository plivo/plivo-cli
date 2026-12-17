Read this on the Audio Streaming path, after the Build and Agent answers in SKILL.md; also for "Readiness" when a streamed call already works. Rules, card, consent wording and the Result question are in SKILL.md. The XML itself is in `stream-xml.md`.

# Audio Streaming: agent, temporary link, app, link, test

Every streamed voice agent needs two addresses: an answer URL that returns the call's XML, and a WebSocket URL that the XML's `<Stream>` points at. Before you leave "The agent", note the answer path and method and the WebSocket URL: every later step uses them.

The Agent answer (SKILL.md) picks the section: **My own agent** below. "Echo test" is `echo-test.md` and "Plivo agent" is `plivo-agent.md`; both come back here for the link, app and test call. A failed call is Debug in SKILL.md.

## My own agent

Testing only: build nothing, check what exists and reuse it. A user with no agent yet is offered the Plivo agent (`plivo-agent.md`) or the echo test (`echo-test.md`). Say "I'm waiting for your agent's answer URL." and ask:

| Header | Question | Options |
|---|---|---|
| Agent address | Where does your agent answer calls? Paste its answer URL in Other. | The address in `<VARIABLE>` (only if the pre-check found one, such as `AGENT_URL`) · It's on this computer: "I'll open a temporary public link to it." · Stop here: "Come back when you have it." |

- On this computer: ask "Which port does your agent listen on? Type it in Other." (header Port) with the ports the pre-check found (Pipecat's `server.py`: 7860) as options; none found: ask in plain text. Then the answer path: the route the pre-check found, else ask the user for it in plain text. Then "The temporary link".
- A variable: pass it as `"$<VARIABLE>"` from the shell; never read or print its value. From `.env`: `( set -a; . ./.env; set +a; <command using "$AGENT_URL"> )`. To tell which address it holds, print only its scheme: `case "$AGENT_URL" in ws://*|wss://*) echo websocket;; https://*|http://*) echo answer;; *) echo unknown;; esac`.
- Only a `wss://` address and no answer route: the user adds a route that returns document A from `stream-xml.md` with that address and its codec (defaults: no recording, the agent speaks first; say so). Then check it as below.
- India: no question about where it runs; the line goes in the feedback list.

### Check it

Five checks, each with what a pass does not prove. Say that with each result:

| Check | Done by | A pass does not prove |
|---|---|---|
| Reachable | step 1: a 2xx within Plivo's 15 seconds | that Plivo can reach it from the internet: this machine and a tunnel both pass |
| Stream XML | steps 1 and 2: `<Response>` root, a `<Stream>` Plivo accepts | that a call connects: it reads the document only |
| WebSocket | step 3: the upgrade is accepted and the stop frame is answered | that the agent holds up on a long call |
| Signature | steps 1 and 3 with a profile that holds a key: the signed request is accepted | that every account's or subaccount's calls pass; a browser-login profile signs nothing, so it is not known |
| Audio both ways | step 3: `play_audio_frames` above 0 | that a caller hears intelligible speech |

The signature is checked over the `<Stream>` URL as written, as Plivo has signed since 23 Nov 2026. An agent that still checks the older `http://` form refuses the test with `AUTH_FORBIDDEN`: tell the user to update the agent, and `--sign-form legacy` tests the old form once. One probe per run: never repeat it in the other form without a new yes, since each can bill the agent's AI services. Never turn the agent's check off to get a pass.

1. `plivo voice streams simulate --answer-url <answer URL> --answer-method <method> --xml-only -o json` requests it as Plivo does (signed, or unsigned with a warning on a browser login), checks the reply, the `<Response>` root and the `<Stream>` rules. Check: exit 0 and `result` `pass`; a failed check exits 1 with `checks[]` in `error.context`. An agent that checks signatures refuses an unsigned request: not a failure. On a browser login the CLI prints that refusal as `fail` on `answer_url` (a 401 or 403 whose hint says the profile "holds no account key"): report it as not known, never fix or retry it, and offer one real test call as the proof (the Call or Call in question, with its yes). A hint that says no profile is logged in is another case: the user runs `plivo login`, then you try again. Method: POST unless the user says the route takes GET only; use the same method in every later command.
2. Compare the XML with `stream-xml.md`: `bidirectional="true"` (the agent talks back), `keepCallAlive="true"`, a `contentType` the agent takes, a `wss://` URL Plivo can reach (not `127.0.0.1`), a `statusCallbackUrl` when the server has one. The URL must work without Basic or bearer credentials and answer well inside Plivo's 15-second limit.
3. One audio probe, after the Readiness question (SKILL.md): `plivo voice streams test --to <wss URL> --bidirectional --duration 5 -o json`. Check: `play_audio_frames` above 0 (`frames_read_back` counts every message, not only audio). It proves only that the endpoint accepts a connection and sends audio back. A logged-in test signs the upgrade as Plivo does (`signed` in the result); an agent that checks another account's token refuses it with `AUTH_FORBIDDEN` (pass `--profile` for that account); a browser login holds no key, so a refusal there is not known. `--expect-audio` exits 1 when no `playAudio` comes back. Use the codec the XML's `contentType` names, in one probe: `audio/x-mulaw;rate=8000` is `--codec mulaw`, `audio/x-l16;rate=<n>` is `--codec l16 --rate <n>`. Never probe the other codec as well: a call uses only the codec the XML names. A codec the CLI cannot send (`audio/x-l16;rate=24000`) is not known. After it, readiness runs `--xml-only` unless the WebSocket URL changes.

### Feedback

A short list: each check that passed; each warning with its fix (from `stream-xml.md` or `debugging.md`); anything not known. India: add "For an Indian number, your agent must run in India." Then:

| Header | Question | Options |
|---|---|---|
| Try a call | Try a call now? | Call me: "Plivo calls your phone and your agent talks." · I'll call in: "I'll link your number to the agent first." · Later |

- Call me: Your phone question, the Call question, then "Test call" with the agent's answer URL.
- I'll call in: "The app" and "Link the number" (each with its preview and yes), then the Call in question.
- External number route (`external-numbers.md`, Option 2): skip Try a call; create the app ("The app"), then go back to that file. Its test replaces both.
- The call fails, or the user said it already failed: Debug in SKILL.md.

## Reply voice

Ask only when the user asks about their own agent's voice (text-to-speech, "Plivo TTS", "Koyal") or says yes to the one line in "Finish". Never for an agent that already speaks: its voice stays (SKILL.md, rules). The Plivo agent (`plivo-agent.md`) already speaks with Koyal.

| Header | Question | Options |
|---|---|---|
| Reply voice | Which voice should speak your agent's replies? | Plivo TTS (Koyal) (recommended): "Plivo's own voices, billed per character. Needs Pipecat 1.18.0 or later." · My agent's own voice: "Keep the service it uses now, such as Cartesia, ElevenLabs or OpenAI." |

My agent's own voice: nothing changes. Plivo TTS (Koyal), Plivo's own text-to-speech model:

1. `plivo skill install tts` when it is not installed (`plivo skill install tts --print` reads it). Follow its steps V2 (the voice and language: ask the language there), V3 (the audio format) and the bullet of V4 for the user's framework. Skip V1: the call path is set here, and the test call is this file's.
2. The user adds `PLIVO_VOICE_ID=<id>` to `.env` beside their other Plivo values, with an editor. Never read, print or ask for a key.
3. Pipecat: `uv add "pipecat-ai[plivo]>=1.18.0"` and replace the agent's `tts = ...` block with the `PlivoTTSService` that V4 shows. Show the change and let the user apply it; edit their agent only when they ask. If `pipecat.services.plivo` does not import, `uv pip show pipecat-ai` must show 1.18.0 or later and the agent must run through `uv run`.
4. Plivo's TTS bills per character, so the agent's greeting costs money as soon as a client connects: the audio probe (`streams test`) and the test call both bill. Before each, estimate the characters of the greeting (the agent writes it: say it is an estimate) and ask "Run a test of about <N> characters now? Plivo bills per character." (header Run test) · Run it · Not now.

## The temporary link

Skip this for an agent on a public `https` host. On this computer: Plivo cannot reach the agent until a temporary public link points at it. Say so in one sentence: "Plivo needs a temporary public link to reach the agent on your computer. It stops when you close it." Ask only when ngrok or the Plivo CLI option qualifies (below); with only Cloudflare left, say "I'll use Cloudflare's free link." and go on:

| Header | Question | Options |
|---|---|---|
| Tunnel | How should Plivo reach the agent on your computer? | Cloudflare (recommended): "Free, no account." · ngrok: "Uses your ngrok account." (only when installed with an authtoken) · Plivo CLI: "One command. It points your app at the link and puts it back when you stop." (only as below) |

- ngrok is offered only when `ngrok config check` prints a config path and `grep -q authtoken <path>` finds a token (never print it).
- `cloudflared` missing: ask the question below. macOS: `brew install cloudflared`. Linux (say "download" for "with Homebrew"): download `cloudflared-linux-amd64` or `cloudflared-linux-arm64` from <https://github.com/cloudflare/cloudflared/releases/latest> into `~/.local/bin` as `cloudflared`, executable.

| Header | Question | Options |
|---|---|---|
| Install | Install Cloudflare's tunnel tool (cloudflared) with Homebrew (Windows: winget)? About 25 MB. | Install · I'll do it |

Cloudflare or ngrok, in the background, on the agent's port (7860 for Pipecat's Plivo example, 8000 for the Plivo agent, 8765 for the echo test):

```bash
cloudflared tunnel --config /dev/null --url http://127.0.0.1:<port> > cloudflared.log 2>&1
grep -oE 'https://[a-z0-9-]+\.trycloudflare\.com' cloudflared.log

ngrok http <port> --log stdout > ngrok.log
curl -s http://127.0.0.1:4040/api/tunnels           # tunnels[].public_url
```

- `--config /dev/null` matters: with a named tunnel's `~/.cloudflared/config.yml` present, a quick tunnel answers 404.
- Wait about 20 seconds after the URL appears before the first request: an early lookup can be cached as "no such host" for minutes.
- Each restart gives a new URL: update the app's answer URL after each one (below).
- One tunnel serves one port: a WebSocket on another port needs its own.

Check through the link: `curl -s -X <method> https://<tunnel><answer path>` returns XML whose `<Stream>` is a `wss://` URL Plivo can reach, and `plivo voice streams simulate --answer-url https://<tunnel><answer path> --answer-method <method> --xml-only -o json` passes. An agent that checks Plivo's signature (the Plivo agent) answers a bare `curl` with 403: that is expected, and the signed `simulate` is the check. An agent whose `/ws` checks no Plivo signature can be driven by anyone with the link: keep it up only while testing.

**Plivo CLI (`plivo voice streams forward`).** Offer it only when both hold: `plivo auth list` shows `credential` `key` for this profile (a 30-day sign-in is refused with `RAW_KEY_REQUIRED` before anything is sent), and a dedicated test app already exists (it changes an app; it does not create one). It is the easy way back in later sessions, because it re-points the app on every run.

```bash
plivo voice streams forward --number <+number> --app <app_id> --to ws://127.0.0.1:<port>/ws --dry-run   # shows the answer URL it replaces
plivo voice streams forward --number <+number> --app <app_id> --to ws://127.0.0.1:<port>/ws -y -o table # background; wait for the "Ready" line
```

- It saves the app's answer URL, opens a link (localhost.run over ssh by default, or ngrok when installed; `--tunnel` picks), serves its own answer XML (a bidirectional, keepCallAlive, mu-law 8 kHz `<Stream>`), passes the audio to `--to`, and restores the answer URL when stopped.
- Every number on that app follows it while it runs: use a dedicated test app.
- Stop it with Ctrl+C, SIGINT or SIGTERM. SIGKILL skips the restore (the next run on that app restores it). If the link drops, it restores and exits 3.
- In JSON mode it prints nothing until it exits: use `-o table` to see the link.
- Never add `--insecure-skip-signature`, even if the user asks: anyone with the link could drive the agent. Fix the cause instead (the token, the link or the signing form).

## The app

Incoming or both only. Outgoing only builds no app: `calls make` takes the answer URL directly ("Test call"). Name it `audio-stream-<bot>-<n>`: `<bot>` is `echo` for the echo test, `plivo` for the Plivo agent, else `custom`, `<n>` one more than the highest in use. List the ones in use (the API matches `app_name` by prefix):

```bash
plivo api GET /Application/ --query app_name=audio-stream-<bot>- --query limit=20 -o json   # while meta.next is set, add --query offset=20, 40, ...
```

Count only exact `audio-stream-<bot>-<digits>` names. If one exists, record its `answer_url` and `answer_method`, list the numbers on it (every page of `plivo numbers list -o json`, keep those whose `application` ends `/Application/<app_id>/`), and ask:

| Header | Question | Options |
|---|---|---|
| Create app | Reuse <latest app name>, or create <next app name>? | Reuse <latest app name>: "I'll point it at this test." · Create <next app name> |

Recommend Reuse only when no other number is on it: an update reroutes every number on the app. To reuse: `plivo account applications update <app_id> --answer-url <url> --answer-method <method> --dry-run`, then the same with `--yes` in place of `--dry-run`. To create, preview and ask:

```bash
plivo account applications create --app-name audio-stream-<bot>-<n> \
  --answer-url https://<host><answer path> --answer-method <method> --dry-run
```

| Header | Question | Options |
|---|---|---|
| Create app | Create a Plivo app called <app name>? It tells Plivo where to send calls. Free, and nothing changes on your number yet. | Create it · Not now |

Run it again with `--yes` in place of `--dry-run`. Check: `plivo account applications get <app_id> -o json` shows that answer URL and method.

## Link the number (incoming only)

Linking moves all the number's incoming calls and messages to the app. Preview `plivo numbers update <number> --app-id <app_id> --dry-run`, then ask:

| Header | Question | Options |
|---|---|---|
| Link | Send calls on <masked number> to your voice agent? Its calls and SMS stop going to <old app name> until you switch back. I'll do that for you at the end. | Yes, switch it · Keep it on <old app name> |

For a number on no app, the second sentence becomes "Once linked, it can move to another app later, but it can't go back to having no app." and the second option "Not now". Run it with `--yes` in place of `--dry-run`. Check: `application` in `plivo numbers get <number> -o json` ends `/Application/<app_id>/`.

On an Indian number, `numbers update` refuses the link (`--dry-run` included) when the KYC application is not `accepted`, cannot be read, or is missing (`This number has no KYC`). Fix it in `india.md`; never add `--force`.

## Readiness

Read-only. Run it before the first test call (stage 5), for "it already works", and before go-live. Levels, in order. Own agent: before the full run ask the Readiness question (SKILL.md), unless that yes was already given for a `streams test` this setup (then use `--xml-only`; the audio is proven). The echo test has no AI services: skip the question. The Plivo agent runs `--xml-only` only (`plivo-agent.md`): its audio is proven by the test call.

| Level | Adds | Cost |
|---|---|---|
| `--dry-run` | account reads only: number, app, India compliance, credit | none |
| `--xml-only` | requests the live answer URL and checks the XML | the user's server handles one request |
| full (no flag) | opens the agent's WebSocket and sends audio | can use the agent's AI services |

- **Incoming:** `plivo voice streams readiness <+number> -o json`. It checks the number, its app and that app's answer URL.
- **Outgoing only:** the number has no app to check, so check the agent's address instead: `plivo voice streams readiness --from <+caller ID> --to <+phone> --answer-url "<agent answer URL>" --answer-method <method> -o json` (pass `--answer-method`: it defaults to GET). It checks the caller ID is on this account, that an Indian caller ID has accepted KYC and calls only Indian numbers, and the credit; then it requests that address.
- **Both:** the incoming form before the incoming test; the outgoing form before the outgoing test, once the phone is known.

Fix every `fail` first, except an `answer_url` 401 or 403 whose hint says the profile "holds no account key" (a browser login): that is not known, not a failure, and one real test call is the proof. `unknown` means a check could not be made or the call was not simulated: not passed. Geo permissions and the concurrent call limit have no API: `info` lines say where in the console to look. A tunnel host is a warning while testing, a blocker for go-live. A Plivo-hosted answer URL (a console flow or an agent) is not simulated.

## Test call

Each test call has one yes: Call in is asked before the user dials; Call is asked after the `calls make --dry-run` preview, never before it as well. The user talks for 10 seconds or more and the agent answers.

- **The user calls in:** give the number in full. For an Indian number, from an Indian phone. Before it, note the UUIDs in `plivo voice calls list --to <number> --direction inbound --limit 5 -o json`; after it, list again and take the new one (if several, the one whose `from_number` is the user's phone). The list shows completed calls only: retry after a few seconds.
- **Plivo calls the user:** the number from the Your phone question. Pass it as `+<country code>...`. Preview `plivo voice calls make --from <number> --to <phone> --answer-url <answer URL> --answer-method <method> --dry-run`, show it, ask the Call question, then run it with `--yes`. The `request_uuid` it returns only means Plivo accepted the request; it is also the call's UUID. `calls make` sets no time limit: if the call is still up after about 2 minutes (`plivo voice calls get <request_uuid> --live -o json` returns it), preview `plivo voice calls hangup <request_uuid> --dry-run`, ask, then run it with `--yes`. A 403 `Calls to this destination region are barred`: `setup.md`, "Geo permissions".

## Check the call record

The phone can ring 30 seconds or more after `calls make`. Ask the Result question only after the call ends: poll `plivo voice calls get <uuid> --live -o json` every 10 seconds until it is gone (or 2 minutes). Until then `calls get` without `--live` returns 404 (the record is written when the call ends): that is not a failure.

```bash
plivo voice calls get <call_uuid> -o json        # call_duration, hangup_cause_code, hangup_cause_name, hangup_source
```

Pass when: the Result answer is "Yes, it worked", `call_duration` is 10 seconds or more, and `hangup_cause_name` is `Normal Hangup` or `End Of XML Instructions` (4010, the normal end of a keepCallAlive stream) after a real conversation. Otherwise go to Debug in SKILL.md: slow or choppy, Call Insights (`debugging.md`); silence, "Silence, then 4010"; no call, the record, then geo permissions.

## Finish: what to tell the user

- Running here: "The number answers only while the agent and the temporary link run. Each restart of the link gives a new address, so update the app with:" `plivo account applications update <app_id> --answer-url https://<new host><answer path> --answer-method <method>` (preview first). With the Plivo CLI link, run `forward` again instead.
- For a reused app: its previous answer URL, so the user can put it back.
- "Anyone with the temporary link can reach your voice agent. Keep it running only while you test."
- Going live without this computer: `go-live.md`.
- After a passing test call on the user's own agent, say once, as an optional next step: "Your agent can also speak with Plivo's own voice, Koyal. Say so and I'll show you how." ("Reply voice" above). Never again in this setup, and never when the user already chose a voice. The agent's voice is never switched unasked.
- Docs: `plivo docs show voice-agents/audio-streaming/integration-guides/pipecat/overview` (the Pipecat quickstart), `plivo docs show voice-agents/audio-streaming/xml/stream` (the `<Stream>` element).

## Transfer to a human

For a streamed call whose answer URL the user's server controls. A platform on a SIP trunk transfers with SIP REFER instead (`sip.md`). Docs: `plivo docs show voice/use-cases/transfer-to-human-agent`, and its live subpages `plivo docs show voice/use-cases/transfer-to-human-agent/sip-auth-forward` and `plivo docs show voice/use-cases/transfer-to-human-agent/multiparty-call`.

| Header | Question | Options |
|---|---|---|
| Transfer | Where does the person answer the transferred call? | A phone number: "Plivo dials the person's phone. Simplest." · A contact centre over SIP (recommended for contact centres): "Plivo dials your contact centre's SIP address." |
| Briefing | Should your agent brief the person before the caller is connected? | No, connect straight away: "A cold transfer." · Yes, brief them first: "A warm transfer, using a Multiparty Call. More work on your server." |

Ask both in one call; the answers combine:

| Transfer | Briefing | Build |
|---|---|---|
| Phone number | No | "To a phone number" (E1) |
| Contact centre over SIP | No | "To a contact centre over SIP" (E2, with the login) |
| Phone number | Yes | "Warm transfer", `to` the person's phone |
| Contact centre over SIP | Yes | "Warm transfer", `to` the contact centre's SIP address, plus "Warm transfer to a contact centre over SIP" |

Only a Multiparty Call does a warm transfer (the agent briefs the person while the caller is on hold). A cold SIP transfer can still send what the agent learned in SIP headers.

The transfer changes the answer XML of a number that already takes calls: say so, and suggest building it on a second app and number first (`setup.md`), then moving the live number. The test call has a second billed leg, to the person: add "and the call to the person" to the billing line of the Call in or Call question.

### While the call is on a `<Stream>` (phone number and SIP)

With `keepCallAlive="true"` the `<Stream>` runs alone, and the transfer XML runs only after the stream disconnects. If the WebSocket never closes, the transfer never runs.

- The agent closes its WebSocket when it decides to transfer. Keep `keepCallAlive="true"`: closing the socket is what lets the call go on, not removing the attribute.
- Put `<Wait length="30"/>` right after `<Stream>` in the answer XML (`stream-xml.md`, E3). If the agent closes its socket before the transfer arrives, the call waits instead of ending. Set `length` to cover the time between closing the socket and the server's transfer.
- The server's transfer: `plivo voice calls transfer <call_uuid> --legs aleg --aleg-url <transfer URL> --dry-run`, then `--yes`; that URL returns E1 or E2. Or, in the same document, a `<Dial>` or `<Redirect>` after `<Stream>` (F).
- Stopping the stream through the API instead of closing the socket: transfer first, then `plivo voice calls streams stop <call_uuid>` (preview, yes). Stopping first lets the leg run to the end of its current document, which can end the call.
- `streamTimeout` defaults to 86400 s: set a realistic ceiling so a stream that never closes cannot hold a call open.
- Transfers still drop or never run: use the Multiparty Call option (the caller's call runs no `<Stream>`, so nothing waits).

### To a phone number

Return E1 (`stream-xml.md`): `<Dial>` with `<Number>`. Plivo calls the number; when the person answers, the legs are bridged and the agent leaves. Works with any mobile or landline and needs nothing from a network team. The outgoing leg is billed for the whole transferred call. A direct SIP caller (`external-numbers.md`) needs `callerId` on `<Dial>` set to a Plivo number the user rents, or the transfer fails with 3030. A transfer to a phone number that connects, when SIP to the same team does not, proves the fault is on the SIP path.

### To a contact centre over SIP

Return E2: `<Dial>` with `<User sipAuthUsername="..." sipAuthPassword="...">sip:agent@<contact centre host></User>`. Give `<User>` a SIP URI with a hostname. Plivo sends the INVITE without credentials; on 401 or 407 it re-sends with them. `sipAuthPassword` is 8-128 characters and required whenever `sipAuthUsername` is set. The user puts both in their server's config; never in chat.

Steps: (1) the contact centre's SIP URI from its admin dashboard; (2) its digest username and password; (3) the contact centre opens its firewall (list below), the one part the user cannot do; (4) the agent's transfer logic returns E2; (5) test: the person's phone rings, both sides hear each other, the Dial `action` URL gets `DialStatus=completed`. Rejected credentials end with `sip_auth_failed` (4240).

Context for the person: `sipHeaders="Reason=refund,OrderId=1234"` on `<User>`; each arrives as `X-PH-<name>`. Letters and digits only. Names with the prefixes `PH-`, `Plivo`, `FS-`, `SipAuth`, `ZT-`, `Twilio`, and `ClientRegion`, are dropped silently.

What the contact centre must do (send this list to whoever runs it):

- If its firewall filters by IP: allow Plivo's External SIP endpoints (call setup) and RTP media servers (audio): `plivo docs show voice/concepts/firewall-network-configuration`. Both ranges: credentials get the call accepted, the audio still has to reach it.
- Issue the SIP credentials, if it authenticates incoming calls.
- Advertise a public IP address in its `Contact` header and SDP.
- Offer PCMU or PCMA.
- Allow Plivo without pinning the rule to a source port.

If it cannot allow Plivo, transfer to one of its phone numbers instead.

### Warm transfer (Multiparty Call)

Only when the user's server controls the call (it serves the answer URL); a platform that answers calls for the user: use one of the other two. The caller's answer URL returns G (`stream-xml.md`): a `<MultiPartyCall role="customer" stayAlone="true" endMpcOnExit="true">` with its own name per call (Add a Participant joins any live MPC of that name) and `statusCallbackEvents="participant-state-changes"`. The server saves the `MemberID` from each `ParticipantJoin`. The agent connects over WebSocket with the same `start`, `media` and `playAudio` messages as on `<Stream>`.

1. **Add the AI agent** when the caller's `ParticipantJoin` arrives, with role `ai-agent`. Preview, then the same with `--yes`:
   ```bash
   plivo voice multiparty participant add <mpc name> --role ai-agent --from <+Plivo number> --to <any Plivo number on the account> --ai-agent-stream-service-url wss://<agent>/stream --ai-agent-stream-content-type "audio/x-l16;rate=8000" --dry-run
   ```
   `to` is required but not dialled for an `ai-agent`. Set the content type to what the agent uses on `<Stream>` (default `audio/x-l16;rate=8000`).
2. **Warm only: hold the caller**, not mute (a muted caller still hears the briefing): `plivo voice multiparty participant hold <mpc name> <caller MemberID>`.
3. **Add the person** with role `agent`, `to` a phone number or SIP endpoint: `plivo voice multiparty participant add <mpc name> --from <+Plivo number> --to <+phone> --role agent --dry-run`, then `--yes` (billed). A SIP endpoint, or context for the person: `plivo api POST /MultiPartyCall/name_<mpc name>/Participant/ --body '{"role":"agent","from":"<+Plivo number>","to":"sip:agent@<contact centre host>","sip_headers":"Reason=refund,OrderId=1234"}' --dry-run`, then `--yes` (`sip_headers` is `key=value`, comma-separated).
4. **Warm only:** the agent briefs the person, then `plivo voice multiparty participant unhold <mpc name> <caller MemberID>`.
5. **Remove the AI agent** only after step 4: the person has been briefed and the caller is unheld, so the two can talk. Not on the person's `ParticipantJoin` (that is when the briefing starts); a cold transfer, with no briefing, removes it on that event. `plivo voice multiparty participant kick <mpc name> <AI agent MemberID> --dry-run`, then `--yes`.
6. **End the MPC** on the person's `ParticipantExit`: `plivo voice multiparty end <mpc name> --dry-run`, then `--yes`. Without it the caller stays alone (`stayAlone`).

These run from the user's server at call time (the API calls in the docs); the CLI commands are for a test. No `ParticipantJoin` for the person means no answer: unhold the caller (`participant unhold`) and keep the AI agent in the call, so it can tell the caller or try someone else (`add-participant-api-events` in `statusCallbackEvents` gives each dial's result). Hold music: `customerHoldMusicUrl` on `<MultiPartyCall>` must return XML with `<Play>`, `<Speak>` or `<Wait>`, not an audio file.

### Warm transfer to a contact centre over SIP

The Multiparty Call path above, with step 3 `to` the contact centre's SIP URI. From "To a contact centre over SIP", these still apply: (1) the SIP URI from its admin dashboard, with a hostname; (3) "What the contact centre must do": both Plivo IP ranges on its firewall (call setup and audio), a public IP in `Contact` and SDP, PCMU or PCMA, no source-port pinning.

The login: the docs give `sipAuthUsername` and `sipAuthPassword` only on `<User>` (a cold SIP transfer). Add a Participant shows no login field: do not invent one. If the contact centre asks Plivo's calls for a login (401 or 407), say so and offer what the docs cover:

| Header | Question | Options |
|---|---|---|
| SIP login | Your contact centre needs a login, which a warm transfer can't send yet. What now? | Warm, to its phone number: "Your agent still briefs the person." · Cold, over SIP with the login: "No briefing; context goes in SIP headers." · Ask Plivo support: "Whether a warm transfer can send a SIP login." |

### Test it and handle failures

Test in this order: a transfer to a phone number that reaches the same team first (it proves the XML, the app and the account), then the SIP endpoint, then speak from each end (one-way audio is a one-way RTP rule). The Dial `action` URL gets `DialStatus` and `DialHangupCause`: the agent should fall back (another endpoint, a phone number, or tell the caller) on `failed`, `timeout`, `no-answer` or `busy`. The human leg's `DialBLegHangupCauseCode`, `DialBLegHangupCauseName` and `DialBLegHangupSource` go only to the Dial `callbackUrl`. Set `dialMusic` on `<Dial>` so the caller does not hear silence while it rings. Passed when one test transfer reports `DialStatus=completed` and caller and person hear each other. Codes and symptoms: `debugging.md`, "Transfers to a human".

## Forward to a mobile when the agent is down

The answer URL decides per call: return `<Dial>` to the user's mobile instead of `<Stream>` when the agent is unavailable. Writing that XML (ring time, voicemail after it) is in the `plivo-voice-xml` skill; a fallback answer URL for an answer URL that fails is in `go-live.md`.
