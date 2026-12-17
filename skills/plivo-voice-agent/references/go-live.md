Read this for outgoing calls ("Outbound", before the first call to anyone other than the user), after a passing readiness check, and before real callers ("Go live"). Rules, card and consent wording are in SKILL.md.

# Go live, outbound checks, operating

## Go live: Audio Streaming

- Host the agent on your own domain with a valid certificate, near the callers (Mumbai for India, US East or West for the US). A stopped or rotated tunnel turns every call into a 7011.
- A Plivo agent (`plivo-agent.md`): the package repository (<https://github.com/plivo/AI-Voice-Agents>) has a `Dockerfile` that builds one agent into a container: clone it, copy `voice_agent.py` into the clone, and build there (`docker build --build-arg AGENT=voice_agent.py --build-arg PROVIDERS=<the Pipecat extras> -t my-agent .`). It listens on port 8000 (`PORT` changes it) and answers `/health` with 200 with no signature, for the host's health check. Set `PUBLIC_URL` to the production `https` address (no slash), the keys as the host's secrets, and the app's answer URL to `<PUBLIC_URL>/answer`.
- Run the checks in `streaming.md` ("My own agent", "Check it") against the production host. Then preview `plivo account applications update <app_id> --answer-url https://PROD<answer path> --hangup-url https://PROD<hangup path> --dry-run`, show the values being replaced, apply after approval. Use the agent's real routes: a Plivo agent (`plivo-agent.md`) answers on `/answer`; for any other agent take the paths from its code or ask. Never assume a path or a port.
- Fallback answer URL: preview `plivo account applications update <app_id> --fallback-answer-url https://PROD<fallback path> --dry-run`, then `--yes`. The fallback can return a `<Dial>` to a person (writing it: `plivo-voice-xml`).
- Readiness (`streaming.md`): no `fail`, and no tunnel warning.
- Set `statusCallbackUrl` on `<Stream>`: the only push signal for `DroppedStream` and `DegradedStream`.
- Make every callback handler idempotent: Plivo retries. Key stream callbacks on `StreamID` plus the event, call callbacks on `CallUUID`.
- Alert on the 7011 rate: an answer URL that fails under load keeps producing 7011s. Plivo's Voice Alerts email you when callback failures pass 5%: `plivo docs show voice/concepts/voice-alerts`.
- One test call against production before the first external caller (with a yes, SKILL.md stage 5).
- Docs: `plivo docs show voice-agents/audio-streaming/concepts/best-practices` (running a streamed agent), `plivo docs show audio-streaming/deploy/us-call-quality-and-cps` (US).

## Go live: SIP trunking

- The readiness check in `sip.md` passes for every direction in use, including `sip test`; warnings understood. Over UDP (Vapi) `sip test` stays `unknown`: that is accepted, and a passing test call in each direction is the proof instead.
- A fallback URI on the incoming trunk; an encryption decision made on both sides; passwords only in `.env` or a secret store; IP lists narrow.
- Geo Permissions (console: Zentrunk, Geo Permissions) trimmed to the countries the agent calls: `plivo docs show sip-trunking/concepts/geo-permissions`.
- SIP trunking rejects calls over the account's limits (5180, 5190) and never queues them: pace the dialer. The limits are on the console (Organization settings > Account limits).
- India: every check in `india.md`. US: a Plivo caller ID.
- Docs: `plivo docs show voice-agents/sip-trunking/overview`, `plivo docs show sip-trunking/deploy/us-call-quality-and-cps` (US), `plivo docs show voice-agents/sip-trunking/deploy/calling-in-india` (India).

## One app for many customers

- One application can serve every customer: route on `To` (the number dialled) and build the `wss://` URL per call on your server, with `CallUUID` or a short id in it.
- A subaccount per customer only when they need their own numbers, their own signing token (`X-Plivo-Signature-V3` is signed with the token of the subaccount that owns the number) or separate call records. Subaccounts inherit the parent's geo permissions, which can be overridden per subaccount.
- The same number can serve people and a voice agent: the answer URL decides per call whether to return `<Dial>` or `<Stream>`.
- India resellers file one compliance application per end customer (`india.md`).
- The docs give no architecture guidance beyond this: say so if asked.

## Outbound

Run these before the first call to anyone other than the user. A test call to the user's own phone needs only the first two (account currency, caller ID; India: also the application's current status, `india.md` check 2); consent and the rest wait. A test call goes to the user's own phone only, one call per yes: never a list, a loop or another person.

- **Account currency** (any number, any country): `data.meta.currency` from `plivo account usage -o json` (SKILL.md pre-check). `INR`: calls go to Indian numbers only, whatever the caller ID's country; stop any call outside India. Empty (not known): say an INR account cannot call outside India, ask the user to check the account's billing currency in the console, and offer an incoming test until then.
- **Caller ID:** a Plivo number rented on this account (`calls make --from` requires it). Any other caller ID fails 3030 on streamed calls; on SIP anything but a Plivo number on this account risks 4190. US: a rented Plivo number is the only way to STIR/SHAKEN attestation A. India: a Plivo-rented Indian number, which calls Indian numbers only.
- Prove incoming first, or at least the agent checks in `streaming.md` or `sip.md`.
- **Where calls go:** the destination country must be allowed in Geo Permissions (`setup.md`). Barred destinations fail with 2030 (streaming) or 4560/4650 (SIP).
- **Consent:** India, check 5 in `india.md` and the Purpose answer. Have the agent say who it is and why it is calling in its first sentence: people who hang up in the first seconds create short calls.
- **US consent:** a call to a US number that is not the user's can need the called person's consent and a do-not-call check. Read `plivo docs show audio-streaming/deploy/us-tcpa-dnc-compliance` (trunk calls: `plivo docs show sip-trunking/deploy/us-tcpa-dnc-compliance`), say it is not legal advice, and never state the rules yourself. Then ask: "Have the people you will call agreed to it, and do you check the do-not-call lists?" (header US consent) · Yes, both: "I'll go on with the other checks." · Not yet: "Stop at your own phone."
- **Answering machines (streaming):** `calls make --machine-detection true` (or `hangup`) with `--machine-detection-url <url>` delivers `Machine=true` to that URL after the `<Stream>` has started (`--machine-detection-method`, `--machine-detection-time`, `--machine-detection-maximum-speech-length`, `--machine-detection-initial-silence` and `--machine-detection-maximum-words` tune it: `plivo voice calls make --help` lists their ranges). Preview it first. On a machine: hang up, transfer to a voicemail URL, or tell the agent. US: do not hang up on every voicemail; short calls count against the quality thresholds. `plivo docs show voice/concepts/machine-detection`; US thresholds: `plivo docs show audio-streaming/deploy/us-call-quality-and-cps`.
- **Pacing:** Voice API calls above the account's rate are queued and dial late; SIP calls above it are rejected. Pace your own requests. The API itself allows 300 requests per 5 seconds, then answers 429.
- A US-region trial organisation may see "Voice capability is currently disabled for this account" on outgoing calls: the user requests access in the console.
- Measure answer and connect rates by destination, list and time window.

## Operate it

| Watch | How |
|---|---|
| Failed streamed calls | `plivo voice calls list --limit 20 -o json` (20 per page: page with `--offset`; the last 7 days by default). Read `hangup_cause_code`, `hangup_cause_name`, `hangup_source` and duration. Do not filter out 4010: a refused or crashed stream ends that way, so look for 4010s that last seconds |
| Failed trunk calls | `plivo sip calls list --hangup-cause-code 4090 --since "<date>" -o json` (and 4170, 4180, 4590, 4030). Outgoing 4410, 4340 and 4550 are outcomes, not faults, but every unanswered US attempt counts toward the abandoned-call threshold |
| One failure | Debug in SKILL.md, then `debugging.md` |
| Stream drops | `DroppedStream` and `DegradedStream` on your `statusCallbackUrl`; log the raw `Event` |
| Callers hanging up in seconds | Common on streamed calls and not proof of an agent fault. Speak first and fast; keep any `<Speak>` before `<Stream>` short |
| A ceiling | Calls ending 4010 at the same second: `streamTimeout` or your own timer |
| Recordings | `plivo voice recordings list --call-uuid <uuid>` |
| Rehearse before launch | Silence, barge-in, DTMF, an agent timeout, a refused socket and one dropped mid-call, malformed `playAudio`, a busy human, recording on and off, the rollback |
