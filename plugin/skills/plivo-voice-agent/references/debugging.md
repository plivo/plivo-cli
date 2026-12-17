Read this from Debug in SKILL.md, after the call record says which kind of call it is: a streamed (Voice API) call or a SIP trunk call. Read only that kind's section (a call the Plivo agent package answered starts with its own table): the two code tables reuse numbers with different meanings (4010, 4090, 3010 and others). Rules, card and the Fix question are in SKILL.md.

# Debugging a failing call

Run each step once, keep the evidence, and place no new billed call until the failed step passes. Reading records and `--xml-only` checks is free; a step that opens the agent's WebSocket (step 3 below) can use its AI services: ask the Readiness question (SKILL.md) first. Stop at the first step whose evidence explains the failure: skip the rest, step 3 included. What the answer URL returns now is today's setup, not proof of what it returned at call time: say so. Plivo's call debugger comes last, only when the evidence does not explain the failure:

| Header | Question | Options |
|---|---|---|
| Debugger | Want Plivo's call debugger to explain this call? It can take a couple of minutes. | Yes, run it · No, stop here |

It runs `plivo voice calls diagnose <call_uuid>` or `plivo sip calls diagnose <call_uuid>`, once per call: it shares a small per-account rate limit with `plivo ask`, so never loop it. The answer is free text; tell it to the user in plain words.

## Which kind of call

- A call ID found by neither `calls get` (a cut-off ID): ask for the full ID, or list recent calls: `plivo voice calls list --limit 20 -o json`, `plivo sip calls list --since "<UTC>" -o json`.
- No call ID: read the number's `application` (`plivo numbers get <number> -o json`): `/Application/<id>/` is Audio Streaming, `/Zentrunk/Trunk/<id>/` is SIP trunking.

## Symptoms that are not a code

| Symptom | What it means | Next |
|---|---|---|
| A callee is called again, from a Plivo number they do not know (India) | India carrier failover: the call was retried once from the account's fallback number (`plivo docs show voice/concepts/carrier-failover`) | Expected. Find the fallback number on the account and tell the user |
| Calls to Indian landlines fail, calls to mobiles work | The landline number format (`india.md`, "Dialling Indian landlines") | Fix the format before raising it with Plivo |
| The caller hears nothing, the call ends in seconds (streaming) | "Silence, then 4010" below | |
| The test call never came | The record, then geo permissions (`setup.md`) | |

## Plivo agent (`plivo-agent.md`)

Start here when the call was answered by the Plivo agent package (an app with answer URL `<PUBLIC_URL>/answer`); the streamed-call steps below still apply after it.

| What you see | Cause | Fix |
|---|---|---|
| The caller hears an error or nothing, and the agent's terminal shows 403 on `/answer` | `PUBLIC_URL` is not the address Plivo called: the temporary link changed, or one of the two has a trailing slash or another path | Restart the agent with `PUBLIC_URL` set to the app's answer URL without `/answer` and without a slash; update the app's answer URL if the link changed |
| The stream is refused at once: the agent's log shows `"WebSocket /ws" 403`, and `streams test` says `AUTH_FORBIDDEN` | The agent refused the stream's signature: the package is older than 0.2.1 (it does not know the `wss://` address Plivo signs), or `PLIVO_AUTH_TOKEN` is another account's token | `.venv/bin/python -c "from importlib.metadata import version; print(version('plivo-voice-agent'))"` for the version: `.venv/bin/python -m pip install -U "plivo-voice-agent>=0.2.1"` and restart. Same version or newer: `PLIVO_AUTH_TOKEN` must be the token of the account that owns the number |
| The call connects, then silence | A model key is missing or wrong | Check the key names in `.env` (names only), then run the agent with `LOGURU_LEVEL=DEBUG` to read the provider's error |
| `KeyError` at start | The traceback names a variable that is in neither the environment nor `.env`, or `PUBLIC_URL` is not set | Check the key names (step 4 of `plivo-agent.md`), then start it as in step 5 (the start line loads `.env` when it exists and sets `PUBLIC_URL` inline, into `agent.log`) |
| `address already in use` at start | Another program has port 8000 | `PORT=8010` for the agent and `--url http://127.0.0.1:8010` for the link |
| No request reaches the agent | The link is not running, or the number is not on the app | `plivo numbers get <number> -o json`, and the link's log (`streaming.md`, "The temporary link") |
| An India number does not connect | No accepted compliance application, or the agent runs outside India | `india.md` |

A 403 that stays after `PUBLIC_URL` matches: the profile's token is another account's. Never turn the agent's signature check off to get past it.

## Streamed calls (Voice API)

First check what the number points at: `application` in `plivo numbers get <number> -o json`. The most common first-call failure is a number on another app, so the agent's answer URL is never fetched; a console flow app with no working flow answers with JSON, which the record reports as 8011.

1. `plivo voice calls get <call_uuid> -o json`: `hangup_cause_code`, `hangup_cause_name`, `hangup_source`, `answer_time`, `bill_duration`; after a handoff, read the human's leg too. `plivo api GET /Call/<call_uuid>/` has the full record.
2. For 4010, 7011 or 8011, check what the answer URL returns now: `plivo voice streams readiness <+number> --xml-only -o json` (incoming; no audio), or for an outgoing call `plivo voice streams simulate --answer-url <the answer URL the call was placed with> --answer-method <method> --xml-only -o json`. Compare the body with `stream-xml.md`, "Check the XML". For 7012/8012, 7013/8013 or 7014/8014, request the action, transfer or redirect URL that failed the same way (those documents need no `<Stream>`).
3. Only if steps 1 and 2 do not explain it, and after the Readiness question: `plivo voice streams test --to <stream URL> --bidirectional --duration 5 -o json` against the stream URL.
4. Console: Voice, Logs, Calls, the call (`plivo open call <call_uuid>`). Audio Streams has each stream's debug log (events, the `DroppedStream` text, the stream's hangup reason); Call Insights flags one-way, broken or robotic audio, audio lag and slow connects per leg (not for every phone call, and the docs do not say how they apply to the WebSocket leg).
5. The Debugger question above; then `plivo ask --call-uuid <uuid> "<question>"`, or Plivo support with every leg's call UUID, UTC times, the code, name and source per leg, the answer URL's host only, HTTP status and timing from the user's logs, the exact XML body (redacted), the stream callbacks received, the WebSocket close code, and whether `streams test` passes. Never send tokens or caller audio.

### Silence, then 4010

The record does not say who closed the socket; the console's Audio Streams log gives each stream's reason (API request, call hangup, connection error, stream timeout). Most likely first:

1. The XML: no `keepCallAlive` or `bidirectional`, or the number on another or a stale app.
2. The socket never connected: tunnel, TLS or path, or the agent rejected the upgrade by checking its signature over the wrong form of the stream URL (`stream-xml.md`, "Signatures").
3. The agent crashed on start or on the first `media` frame.
4. Nothing playable came back: wrong `contentType` or `sampleRate`, a WAV header inside the base64, or audio not paced in real time.
5. A fixed ceiling: `streamTimeout` or the agent's own idle timer.

A 7011 on an agent behind a temporary link: the agent or the link stopped, or the link restarted with an address the app does not have. Start both, then update the answer URL (`streaming.md`, "Finish").

### Voice API codes on a streamed call

| Code or signal | Meaning on a streamed call | Next |
|---|---|---|
| 7011 Error Reaching Answer URL | No usable HTTP response: 404, 401 or 403 (your auth), 405 (method), 502 or 530 (dead tunnel), a timeout | Step 2; no credentials on the URL; a fallback URL (`go-live.md`) |
| 8011 Invalid Answer XML | A 200 that is not Plivo XML: empty, JSON (often a console flow app: the number is on another app), HTML, malformed, an unsupported `<Speak language>`, Twilio `<Reject/>` | The number's app; the XML check on the exact body |
| 4010 End Of XML Instructions | The normal end of a keepCallAlive stream. Within seconds of answer, also how a refused or crashed stream ends | "Silence, then 4010" |
| 4000 Normal Hangup | A person hung up. Source `Answer XML` means your `<Hangup/>` ran | Nothing |
| 3020 / 3010, source Answer XML, 0 s | `<Hangup reason="rejected"/>` or `reason="busy"` ran first (seen in records; no docs page maps it) | Intended? |
| 7012/8012, 7013/8013, 7014/8014 | The action, transfer or redirect URL was unreachable, or returned bad XML | Step 2, against that URL |
| 6020 Media Timeout | No media for 60 s; the code does not say which side | Both media paths, the carrier, Call Insights |
| 2070 | India only: a leg or the agent's server is outside India | `india.md`, media anchoring |
| 5030 | Over the account's concurrent call limit: rejected at once | Organization settings > Account limits |
| 3030 / 2030 | The caller ID is not a number rented on this account / the destination is barred by geo permissions | Your Plivo number / Voice, Geo Permissions |
| 9100 Machine Detected | `machine_detection=hangup` met a voicemail | Expected |
| 1000 / 1010 | Your Hangup or Cancel API ended the call before answer / the balance ran out | Intended? / add credits |
| 4020 / 4030 | The MultiPartyCall ended, or a participant was removed | Intended? |
| 2020 / 9000 / 9110 (handoff) | The human's SIP endpoint is offline / another parallel leg answered first / the human did not press the `confirmKey` | A number instead / nothing / the confirm prompt |
| 4240 / 4250 (handoff) | SIP credentials on `<User>` rejected / no reply to the challenge | "Transfers to a human" below |
| 4210 | An external carrier sending SIP to your app failed the IP or credential check | `external-numbers.md` |
| 3130 / 3140 | The carrier blocked the call as spam / the caller ID is on a Do Not Originate list | A Plivo number you rent / another number |
| `DroppedStream` (stream callback) | The socket failed to connect or died mid-call; a `DegradedStream` before it means too slow | Server, tunnel, pacing |

Read `hangup_source` before blaming the socket: `Caller` or `Callee` is a person, `API Request` is your Hangup or Cancel API, `Answer XML` is your `<Hangup>`; `Plivo`, `Carrier`, `Error` or `Unknown` need the code. Every other code: `plivo docs show voice/troubleshooting/hangup-causes`. A carrier code, a busy human, an out-of-credit cancel or a person hanging up is not a WebSocket fault.

## Transfers to a human

For a streamed call's handoff (`streaming.md`, "Transfer to a human"). Test a phone number first, then SIP: a phone-number transfer that connects puts any later failure on the SIP path (firewall or credentials), not the XML. The Dial `action` URL and the hangup callback carry these:

| HangupCauseName | Code | DialStatus | Meaning |
|---|---|---|---|
| `sip_auth_failed` | 4240 | `failed` | The SIP credentials were rejected by the remote endpoint |
| `sip_auth_timeout` | 4250 | `timeout` | The remote endpoint did not respond to the digest challenge |
| `no-answer` | none | `no-answer` | The person did not pick up within the dial timeout |
| `busy` | none | `busy` | The person's endpoint is busy |

The agent's server reads `DialStatus` and `DialHangupCause` and falls back: another endpoint, a phone number, or tell the caller.

| Symptom | Fix |
|---|---|
| Transfer never arrives; nothing in the contact centre's logs | Only the RTP ranges are allowed, so the INVITE is dropped. Allow the External SIP endpoints on port 5060 and check the endpoint listens there |
| Dial `action` URL reports an empty `DialBLegUUID` | Nobody answered, so no human leg. Check the SIP URI in `<User>` (`sip:` with a hostname), then that the endpoint is reachable |
| `sip_auth_failed` (4240) | Credentials must match exactly; check the contact centre's auth realm. Some authenticate by IP instead: allow Plivo's addresses rather than send credentials |
| `sip_auth_timeout` (4250) | The endpoint is unreachable or its SIP service is down: check both before re-testing credentials |
| The person answers, no audio | The endpoint must advertise its public IP in `Contact` and SDP |
| Rejected before the person's phone rings | No shared codec: offer PCMU or PCMA |
| Audio one way only | RTP ranges allowed in one direction only: add a rule for each direction |
| The line stays open after one side hangs up | Plivo's in-dialog `BYE` can come from another source port: allow Plivo without pinning source port 5060 |
| Transfer XML does not run while the `<Stream>` (keepCallAlive) is open | The agent closes its WebSocket when it transfers; if transfers still drop or never run, use a Multiparty Call |
| Multiparty Call: the caller hears the briefing | Hold the caller (`hold`), not mute |
| Multiparty Call: the held caller hears silence, not music | `customerHoldMusicUrl` must return XML with `<Play>`, not an audio file |
| The caller hears silence while it rings | `dialMusic` on `<Dial>` |
| A transfer from a direct SIP call (`external-numbers.md`) fails 3030 | `callerId` on `<Dial>`: a Plivo number the user rents |

Every other code: `plivo docs show voice/troubleshooting/hangup-causes`. Full page: `plivo docs show voice/use-cases/transfer-to-human-agent`.

## SIP trunk calls (Zentrunk)

1. `plivo sip calls list -o json` (filters: `--direction`, `--hangup-cause-code`, `--hangup-source`, `--from-number`, `--to-number`, `--since`, `--until`), then `plivo sip calls get <call_uuid> -o json` and `plivo sip calls insights <call_uuid> -o json`.
2. `hangup_source`: `customer` = the platform or SIP server, `carrier` = the phone network, `zentrunk` = Plivo. Map the code with the table below.
3. Console: Zentrunk, Logs, the call (`plivo open sip-call <call_uuid>`). Call Stats shows trunk, transport and secure; SIP logs show the message flow, the final response and a PCAP download. The platform's final SIP response is in no API. The hangup code is Plivo's conclusion and the SIP flow is what the platform said; they can disagree. Reading the flow (observed): incoming with no INVITE to the platform usually means Plivo refused (4590, 4030, 4310); an INVITE repeated with no reply usually ends 4170; otherwise the platform's response is the answer (404 not imported, 401/407 it challenged Plivo, 486 no dispatch rule or agent, 503 down).
4. Re-run `plivo sip test --uri '<uri>'` for incoming failures (`sip.md`, section 1).
5. The Debugger question above (`plivo voice calls diagnose` refuses trunk calls). Then Plivo support with the call UUID and the PCAP.

### Zentrunk codes on a trunk call

"Seen on the wire" is observed, not a Plivo contract: never quote it as one.

| Code (name) | Dir | Seen on the wire | Fix |
|---|---|---|---|
| 3000, 3010 `normal_hangup` | both | 200, then BYE | none (3010 with 0 s: read the platform logs) |
| 4090 `destination_not_found` | in | platform 404 (ElevenLabs: `Does not match any SIP Trunks`) | import `+<number>`; bind an agent or dispatch rule |
| 4170 `request_timeout_customer` | in | INVITE repeated, no reply | URI host, port and transport; firewall; platform online; `sip test` |
| 4150 `proxy_authentication_required` | in | platform 401/407 | stop challenging Plivo, or `authentication_needed` with the same credentials on the URI (the published row names a carrier) |
| 4410 `user_busy` | in | platform 486 | dispatch rule, agent availability, platform concurrency |
| 4350, 5360 | in | platform 480, 503 | platform status; fallback URI; TLS consistency |
| 4420 `carrier_cancelled` | in | caller CANCEL, 487 | none; answer faster |
| 4310 `uri_not_found` | in | no platform leg | set `primary_uri_uuid` |
| 4030 `insufficient_plivo_credits` | any | no platform leg | add credits |
| 4590 `domestic_anchored_terms_not_met` | any | Plivo 403, no platform leg | India: the platform must terminate SIP and media in India (not a KYC check; `india.md`) |
| 4180 `call_rejected_unauthorized` | out | Plivo 403 | credential username and password, or the platform IP in the IP list |
| 4190 `unknown_caller_id` | out | Plivo 403 | caller ID = a Plivo number on this account |
| 4110 `secure_trunking_disabled` | out | | `secure` on the trunk, or non-TLS on both sides |
| 4000 `bad_request` | out | 400, often after 183 | read the packet before any retry; support with the UUID if the INVITE looks valid |
| 4100 `prefix_not_supported` | out | 404 | the number with its country code |
| 4560 `barred_country`, 4650 | out | Plivo 403 Barred Country | enable the country in Geo Permissions (the docs give either code) |
| 4570 `barred_number` | out | Plivo 403 | drop the number, or support if legitimate |
| 4630 | out | 488 | offer PCMU or PCMA; fix the secure flag |
| 4410, 4340, 4550 | out | 486, 480, platform CANCEL | normal outcomes; a 4550 within a second or two is a dialer timeout bug |
| 4090, 4160, 5000, 5300, 5350, 6000, 6040 | out | 404, 502, 503 | carrier or destination: check the number, retry; support if one destination keeps failing |
| 5180, 5190 | any | rejected at once | over the account's call rate or concurrent call limit: pace the dialer |
| 5220, 3040 | any | 200, then a platform 4xx to a re-INVITE | platform logs at the drop time; support with Call-ID and PCAP |
| REFER `NOTIFY 4xx/5xx` | | no hangup code; agent leg stays up | the agent speaks at once (`sip.md`) |

India anchoring has two names: `voice/concepts/india-calling` calls it `violates_media_anchoring` (Voice code 2070); trunk calls end 4590. Filter trunk calls by 4590. Call records sometimes carry other names (`insufficient_credits`, `customer_cancelled`), so filter by code. Every other code: `plivo docs show sip-trunking/troubleshooting/zentrunk-hangup-codes`. For a code missing there, do not invent a meaning: `plivo ask` or Plivo support with the UUID.

Docs: `plivo docs show voice/troubleshooting/hangup-causes`, `plivo docs show sip-trunking/troubleshooting/zentrunk-hangup-codes`, `plivo docs show voice-agents/audio-streaming/troubleshooting/troubleshooting`.
