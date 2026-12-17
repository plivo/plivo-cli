Read this when writing or checking the XML an Audio Streaming answer URL returns, the audio messages the agent sends and receives, stream callbacks, or signature checks. Reached from `streaming.md` or Debug (4010, 7011, 8011). Rules and the card are in SKILL.md.

# Stream XML, audio messages, callbacks, signatures

## Compose the XML

Defaults, used without asking: no recording, and the agent speaks first (document A). Say them in one line ("No recording, and your agent speaks first; tell me to change either."). Ask these only when the user brings up recording, a greeting, a notice or a menu:

| Header | Question | Options |
|---|---|---|
| Recording | Should calls be recorded? | No · Yes, the whole call: "You tell callers and keep the files." |
| Before the agent | What should callers hear before your voice agent? | Nothing, the agent speaks first (recommended): "Fastest start." · A short greeting or recording notice · A keypad menu first |

Take the `wss://` URL and the codec from the agent (`audio/x-mulaw;rate=8000` unless its speech model wants `audio/x-l16;rate=16000`), and always add a stream status callback URL when the user's server has one. Do not ask about `keepCallAlive`, `streamTimeout`, `audioTrack`, `noiseCancellation` or `extraHeaders`: use the attribute table.

Copy the closest document. `{{CallUUID}}` and `{{To}}` are for the user's server to fill in before it returns the XML; Plivo substitutes nothing. A `<Redirect>` or `<Hangup/>` after the `<Stream>` runs when the socket closes.

**A. Stream only**, the shape most deployments run.

```xml
<Response>
  <Stream bidirectional="true" keepCallAlive="true" contentType="audio/x-mulaw;rate=8000" statusCallbackUrl="https://voice.example.com/plivo/stream-status" statusCallbackMethod="POST">wss://voice.example.com/ws/{{CallUUID}}</Stream>
</Response>
```

**B. Record, then stream.** `<Record>` must come first: with keepCallAlive, anything after `<Stream>` runs only once the stream ends.

```xml
<Response>
  <Record recordSession="true" fileFormat="mp3" maxLength="3600" callbackUrl="https://voice.example.com/plivo/recording" callbackMethod="POST"/>
  <Stream bidirectional="true" keepCallAlive="true" contentType="audio/x-mulaw;rate=8000" statusCallbackUrl="https://voice.example.com/plivo/stream-status" statusCallbackMethod="POST">wss://voice.example.com/ws/{{CallUUID}}</Stream>
</Response>
```

**C. Greeting or menu, then stream.** Put a short `<Speak>` (or a `<GetDigits>` menu with `redirect="false"`) before the `<Record>` and `<Stream>` of B. Everything before `<Stream>` delays the agent's first word. Menus, voices and `redirect` rules are in the `plivo-voice-xml` skill (`plivo skill install voice-xml`); the `<Speak>` language rule is below.

**D. Stream plus a MultiPartyCall room.** No `keepCallAlive` here: the room must run after the stream starts.

```xml
<Response>
  <Stream bidirectional="true" contentType="audio/x-mulaw;rate=8000" statusCallbackUrl="https://voice.example.com/plivo/stream-status" statusCallbackMethod="POST">wss://voice.example.com/ws/{{CallUUID}}</Stream>
  <MultiPartyCall role="Customer" coachMode="true" maxDuration="900" maxParticipants="10" record="false" recordParticipantTrack="true" statusCallbackEvents="mpc-state-changes,participant-state-changes" statusCallbackUrl="https://voice.example.com/plivo/mpc-status" statusCallbackMethod="POST">room-{{CallUUID}}</MultiPartyCall>
</Response>
```

**E. Transfer to a human** (`streaming.md`, "Transfer to a human"). E1 and E2 are served from the transfer URL; add `action` on `<Dial>` so the server gets `DialStatus`, and, for a direct SIP caller, `callerId` set to a Plivo number the user rents.

E1, to a phone number:

```xml
<Response>
    <Speak>Connecting you to a human agent now.</Speak>
    <Dial action="https://voice.example.com/plivo/dial-result" method="POST">
        <Number>+14155551234</Number>
    </Dial>
</Response>
```

E2, to a contact centre over SIP (`sipHeaders` optional):

```xml
<Response>
    <Speak>Connecting you to a human agent now.</Speak>
    <Dial action="https://voice.example.com/plivo/dial-result" method="POST">
        <User sipAuthUsername="<sip_username>" sipAuthPassword="<sip_password>" sipHeaders="Reason=refund,OrderId=1234">
            sip:agent@your-contact-center.example.com
        </User>
    </Dial>
</Response>
```

E3, the answer document when transfers are used: a `<Wait>` right after `<Stream>`, so a socket closed before the transfer arrives does not end the call.

```xml
<Response>
    <Stream bidirectional="true" keepCallAlive="true" contentType="audio/x-mulaw;rate=8000">wss://your-ai-agent.example.com/stream</Stream>
    <Wait length="30"/>
</Response>
```

A `<Stream>` or `<Speak>` after `<Dial>` in E1 or E2 runs when the person does not answer, so the caller is not left in silence.

**F. Stream, then hand the call to a URL that decides.** When the agent closes the socket, Plivo fetches the `<Redirect>` URL and runs what it returns: a `<Dial>` to a person, another `<Stream>`, or a `<Hangup/>`. A handoff with no Transfer API call.

```xml
<Response>
  <Stream bidirectional="true" keepCallAlive="true" contentType="audio/x-mulaw;rate=8000" statusCallbackUrl="https://voice.example.com/plivo/stream-status" statusCallbackMethod="POST">wss://voice.example.com/ws/{{CallUUID}}</Stream>
  <Redirect method="POST">https://voice.example.com/plivo/after-agent</Redirect>
</Response>
```

**G. Caller in a Multiparty Call** (warm transfer, `streaming.md`). One MPC name per call. The AI agent joins through the Add a Participant API with role `ai-agent`, not through this XML.

```xml
<Response>
    <MultiPartyCall role="customer" stayAlone="true" endMpcOnExit="true"
        statusCallbackUrl="https://example.com/mpc-events"
        statusCallbackEvents="participant-state-changes">
        call-1234
    </MultiPartyCall>
</Response>
```

## Check the XML before it is served

Check the exact body the URL returns (`plivo voice streams readiness <+number> --xml-only -o json`, or `plivo voice streams simulate --answer-url <url> --answer-method <method> --xml-only -o json`). A pass proves the document only, not that Plivo can fetch it or that a call connects.

**Will break.** Fix before any call:

- An empty body: 8011 if the server answered 200, 7011 if non-2xx or no answer. Read the status before naming a code.
- JSON, HTML or XML that is not well formed (two concatenated documents, a comment containing `--`): 8011. JSON the user did not write usually means a console flow application owns the number: check the number's `application`.
- A root other than `<Response>`, or an empty `<Response/>` (answered, then ended at once with 4010).
- A top-level Twilio `<Reject/>`: fails with 8011 (observed); the Plivo form is `<Hangup reason="rejected"/>`. Plivo's elements: Response, Record, Stream, Speak, Play, GetDigits, GetInput, Dial, Number, User, Conference, MultiPartyCall, Redirect, Wait, Hangup, PreAnswer, DTMF, Message.
- An answer document that can never reach a `<Stream>` (or a `<MultiPartyCall>` the AI agent joins through the API, G), directly or through an action URL. Action, transfer and redirect documents need no `<Stream>`.
- Only `<Hangup/>`: answers and ends at once, and looks like a normal finish.
- A talking agent's `<Stream>` without `keepCallAlive="true"`, except before a MultiPartyCall (D). Without it the next element runs at once, and with nothing after the stream the call ends within seconds with 4010.
- A `<Stream>` with no URL, a scheme other than `wss://` or `ws://`, a localhost host, or a URL over 2048 characters.
- `audioTrack` other than `inbound`, `outbound` or `both`, or `outbound` or `both` with `bidirectional="true"`.
- A method other than GET or POST; `extraHeaders` over 512 bytes.
- An action, callback or `<Redirect>` URL that is not absolute http(s), holds a placeholder or points at localhost; an empty `<Redirect>`, `<Number>` or `<User>`; a `<Dial>` with neither; a `<GetInput>` without `action`.
- A `<Speak language>` the voice does not support (`<Speak language="hi-IN" voice="WOMAN">` logged 8011). `WOMAN` and `MAN` cover da-DK, nl-NL, en-AU, en-GB, en-US, fr-FR, fr-CA, de-DE, it-IT, pl-PL, pt-PT, pt-BR, ru-RU, es-ES, es-US and sv-SE; others need a `Polly.<Name>` voice (`hi-IN` with `Polly.Aditi`, `en-IN` with `Polly.Raveena`; full list `plivo docs show voice/concepts/ssml`).

**Risky.** Say what to check; name no hangup code:

- No `bidirectional="true"`: the caller hears nothing from the agent (right only for transcription or monitoring).
- `contentType` missing or not a documented value: set it explicitly.
- `ws://` instead of `wss://` (the guide requires `wss://`; audio crosses in clear text), `http://` callback URLs, or a temporary tunnel host anywhere.
- No `statusCallbackUrl`: no word of `DroppedStream`.
- Credentials or tokens in the stream URL, `extraHeaders` or a callback URL: Plivo logs them. Use signatures.
- An element with an `action` URL and `redirect` left `true` with more than a terminal fallback below it.
- Anything after `<Redirect>` (dead code); `<Record>` after `<Stream>` or without `recordSession="true"`.
- More than one `<Stream>` (one runs per call); `streamTimeout` under 120 s; `noiseCancellationLevel` outside 60 to 100 or without `noiseCancellation="true"`; `extraHeaders` separated by `;` or not `key=value`.
- Twilio or unknown elements (`<Say>`, `<Gather>`, `<Pause>`, `<Parameter>`): use `<Speak>`, `<GetInput>`, `<Wait>`. Stray text, empty attribute values, a bare `&` (write `&amp;`).

**Style.** `<Dial>` creates a second, billed leg. Recording leaves disclosure, consent and retention to the user.

## Stream attributes

| XML attribute (API parameter) | Use | Why |
|---|---|---|
| `bidirectional` (`bidirectional`) | `true` | Default `false`: the caller hears nothing from the agent |
| `keepCallAlive` (none) | `true`, except before a MultiPartyCall | Default `false`. With it the stream runs alone and later XML runs only when it ends |
| `contentType` (`content_type`) | `audio/x-mulaw;rate=8000` | Always set it: the reference gives the default as `audio/x-l16;rate=8000`, the guide says mu-law. Also documented: `audio/x-l16;rate=8000`, `;rate=16000`, `;rate=24000`; mu-law is 8 kHz only |
| `statusCallbackUrl`, `statusCallbackMethod` | Your URL, `POST` | The only push signal for drops |
| `streamTimeout` (`stream_timeout`) | Omit (86400 s) | When it fires the stream stops and, with nothing after it, the call ends 4010. 300 or 600 s cuts real conversations |
| `audioTrack` (`audio_track`) | Omit (`inbound`) | `outbound` and `both` are not allowed with `bidirectional="true"` |
| `extraHeaders` (`extra_headers`) | `k1=v1,k2=v2`, no secrets | Max 512 bytes; arrives in `start` as `extra_headers` and is logged. Keys with `_` or `-` are seen to work despite a `[A-Za-z0-9]` note on the page: test unusual characters |
| `noiseCancellation`, `noiseCancellationLevel` | Omit, or `"true"` with 60 to 100 (default 85) | Filters the caller's audio |

Docs: `plivo docs show voice-agents/audio-streaming/xml/stream`; the 24 kHz value is on `plivo docs show voice/xml/audio-streaming`.

Limits (audio-streaming guide and best-practices page): stream URL 2048 characters; one stream per call; WebSocket messages up to 64 KB, audio chunks of 16 KB base64 or less; about 20 ms of audio per `media` frame; a playback buffer of 40 s on the best-practices page (`DegradedStream` at 30, 60 and 90% full) and about 60 s in the guide. If the first connection fails, Plivo tries twice more, then drops the stream. Plivo closes the socket when the call ends.

## Audio messages on the WebSocket

Plivo sends JSON text frames, never binary:

| `event` | Key fields |
|---|---|
| `start` | Once: `sequenceNumber` (from 1), `start.callId`, `start.streamId`, `start.accountId`, `start.tracks`, `start.mediaFormat.encoding`, `start.mediaFormat.sampleRate`, `extra_headers` |
| `media` | `streamId`, `media.track`, `media.timestamp`, `media.chunk`, `media.payload` (base64 raw audio, no WAV header) |
| `dtmf` | `dtmf.digit` (`0-9`, `*`, `#`, `A-D`), `dtmf.track`, `dtmf.timestamp` |
| `playedStream` | `name` of a checkpoint that has played |
| `clearedAudio` | `streamId`, after your `clearAudio` |

The agent sends:

| `event` | Body |
|---|---|
| `playAudio` | `media.contentType` (`audio/x-mulaw` or `audio/x-l16`, no `;rate=`), `media.sampleRate` matching the stream, `media.payload` (base64 raw audio, never a WAV or MP3 container) |
| `checkpoint` | `streamId`, `name`; `playedStream` comes back when playback reaches it |
| `clearAudio` | `streamId`; drops the queued audio (barge-in) |
| `sendDTMF` | `dtmf`, a `0-9*#A-D` string |

- Read the codec from `start.mediaFormat`, not from the XML you think you returned.
- No JSON `stop` event is documented in the protocol reference: end on the socket close, and accept a `stop` if one arrives.
- Send audio at real-time pace. Bursting fills the buffer (`buffer_overflow`) and makes `clearAudio` late; use `checkpoint` to learn when a sentence has played.
- The Stream page quotes `sampleRate` as a string and the reference as a number: test what your SDK sends.
- `extra_headers` is metadata, not authentication. Only noise cancellation is documented, not echo cancellation: if the agent hears itself, gate speech-to-text while it speaks.
- One state machine per `streamId`; bound both queues. When the agent falls behind, drop or fail on purpose.
- Time to first word: Plivo publishes no figure for setup time. Read the first steps in the console call debug log and the last in the agent's log.
- `ForwardedFrom` (a forwarded call's original number) arrives on the answer URL request, not in `start`.
- Full schemas: `plivo docs show voice-agents/audio-streaming/concepts/audio-streaming-reference`.

Starting a stream over REST instead of XML: `plivo voice calls streams start <call_uuid> --url wss://... --bidirectional --content-type "audio/x-mulaw;rate=8000"`. Quote the content type (a bare `;` ends the shell command) and always pass it. For status callbacks add `--stream-status-callback https://...`.

## Stream status callbacks

The troubleshooting and best-practices pages and the console logs use `Event` values `StartStream`, `StopStream`, `DroppedStream`, `DegradedStream`; the guide and reference describe `started`, `stopped`, `failed`. Log the raw value. Common fields: `CallUUID`, `StreamID`, `Timestamp`, `From`, `To`, `Direction`. Acknowledge with a 200 (any body). Error strings (`connection_failed`, `authentication_failed`, `invalid_content_type`, `buffer_overflow`): `plivo docs show voice-agents/audio-streaming/troubleshooting/troubleshooting`.

## Callbacks and timeouts

- Answer, fallback and `action` URLs must return Plivo XML; `hangup_url`, `ring_url`, `callbackUrl` and `statusCallbackUrl` need only a 200. Plivo retries, so make handlers idempotent: key stream callbacks on `StreamID` plus the event, call callbacks on `CallUUID` (`plivo docs show voice/concepts/callbacks`).
- Per-URL timeouts, retries and edge region go in a URL fragment such as `#ct=2000&rt=5000&rc=2&er=mumbai` (`plivo docs show voice/concepts/callback-configurations`). It does not apply to a `<Stream>` `statusCallbackUrl`. Still answer with XML well inside 15 s.

## Signatures

- Every Plivo request carries `X-Plivo-Signature-V3`, `X-Plivo-Signature-Ma-V3` and `X-Plivo-Signature-V3-Nonce`. Validate with the SDK helper (Python `plivo.utils.validate_v3_signature`, Node `plivo.validateV3Signature`, Ruby `Plivo::Utils.valid_signatureV3?`, PHP `validateV3Signature`, Java `Utils.validateSignatureV3`, Go `plivo.ValidateSignatureV3`): `plivo docs show voice/concepts/signature-validation`. Where the page disagrees with the SDK, follow the SDK. With several active Auth Tokens a header holds a comma-separated list: accept any match. V3 is signed with the token of the account or subaccount that owns the number, Ma-V3 with the main account's.
- The WebSocket upgrade carries the same headers. Validate it as a `GET` over the stream URL as written: `wss://` (or `ws://`), host and port, the URL-decoded path, and the query decoded, sorted by key, first value of a repeated key, joined as `k=v` with `&`, not re-encoded. Older signatures used `http://` + host, port and path without the query. Accept both forms during the transition, then only `wss://`; `https://` never matches.
- Behind a proxy, validate against the URL Plivo dialled (public host, port, path, query; `https://` for HTTP callbacks). If validation fails and no XML is returned, the call ends 7011 or 8011, so reject only what is surely not Plivo's. Never log the token.
- Before go-live, test it: a real GET and POST pass; a changed form value, host, scheme, port or path fails; a missing signature or nonce fails; both tokens pass while rotating; a repeated callback has no second side effect.
- Before recommending a Plivo stream or SDK package, check it is published for the user's language; otherwise use the raw protocol, which is fully documented.
- Firewalls: Plivo calls from regional edge IPs (`plivo docs show voice/concepts/firewall-network-configuration`). Without an allow-list, rely on signatures.
