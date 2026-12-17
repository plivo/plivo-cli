Read this when the Agent answer is "Echo test", or the user wants to check the line before any agent exists. Rules, card, consent wording and the Result question are in SKILL.md; the temporary link, app, link, test call and call record are in `streaming.md`; the XML and audio messages are in `stream-xml.md`.

# Echo test: no AI, no keys

A small test agent that sends the caller's voice straight back. It has no speech-to-text, model or voice, so it needs no keys and only the Plivo call is billed. A pass proves the number, the app, the temporary link and the audio path. It says nothing about the user's real agent.

It runs on this computer, on port 8765: `/answer` (any method; use POST) returns the XML and `/ws` is the WebSocket.

## Start it

1. `uv --version`. Missing: ask the user to install uv (<https://docs.astral.sh/uv/>). The script needs nothing else.
2. Write `echo_bot.py` in the project folder. If one is already there and is not this script, name it `plivo_echo_bot.py` instead: never overwrite a file.

```python
# /// script
# requires-python = ">=3.11"
# dependencies = ["aiohttp>=3.9"]
# ///
import json
import os
from xml.sax.saxutils import escape

from aiohttp import WSMsgType, web

XML = ('<Response><Stream bidirectional="true" keepCallAlive="true" '
       'contentType="audio/x-mulaw;rate=8000">{url}</Stream></Response>')


async def answer(request):
    url = f"wss://{request.host}/ws"
    return web.Response(text=XML.format(url=escape(url)), content_type="application/xml")


async def echo(request):
    ws = web.WebSocketResponse()
    await ws.prepare(request)
    async for msg in ws:
        if msg.type != WSMsgType.TEXT:
            continue
        event = json.loads(msg.data)
        if event.get("event") == "media":
            await ws.send_json({
                "event": "playAudio",
                "media": {
                    "contentType": "audio/x-mulaw",
                    "sampleRate": 8000,
                    "payload": event["media"]["payload"],
                },
            })
    return ws


app = web.Application()
app.add_routes([web.route("*", "/answer", answer), web.get("/ws", echo)])
web.run_app(app, host="127.0.0.1", port=int(os.environ.get("PORT", "8765")))
```

3. Start it in the background: `uv run --script echo_bot.py` (`PORT=<n>` for another port). Keep it running until the test is over.

## Check it here (free, no call)

```bash
curl -s -X POST http://127.0.0.1:8765/answer
plivo voice streams test --to ws://127.0.0.1:8765/ws --bidirectional --duration 3 -o json
```

The first prints a `<Stream>` with a `wss://` address built from the host it was asked on, so it is only right once the temporary link is up. The second needs `play_audio_frames` above 0 (`frames_read_back` counts every message, not only audio); it proves the echo agent works, not that Plivo can reach it.

## Connect it

The same steps as an own agent in `streaming.md`, with these values:

- **The temporary link** on port 8765. Answer path `/answer`, method POST, WebSocket `wss://<tunnel>/ws`.
- **Check through the link:** `curl -s -X POST https://<tunnel>/answer` returns a `<Stream>` pointing at `wss://<tunnel>/ws`, and `plivo voice streams simulate --answer-url https://<tunnel>/answer --answer-method POST -o json` passes with `stream.play_audio_frames` above 0 (a warning that no `statusCallbackUrl` is set is expected). Do not ask the Readiness question: the echo agent has no AI services to bill.
- **The app:** `audio-stream-echo-<n>` ("The app"), then "Link the number" (incoming). Outgoing only: no app; `calls make` takes `--answer-url https://<tunnel>/answer --answer-method POST`.
- India: the line in "Feedback" (`streaming.md`) applies: an Indian number's calls stay in India, so run the echo agent in India.

## Test call

The questions in SKILL.md, worded for the echo test:

- Call in: "Call <number, in full> from your phone now and talk for 10 seconds. You should hear yourself repeated. Plivo bills a short incoming call." (header Call in) · I called · Not now
- Call: "Call <masked phone> now? Answer and talk for 10 seconds. You should hear yourself repeated. Plivo bills a short call." (header Call) · Call me · Not now
- Result: "Did you hear your voice repeated?" (header Result) · Yes, clearly · Slow or choppy · Silence · The call did not connect

The call record is checked as in "Check the call record" (`streaming.md`). A silent call: the Debug section of SKILL.md.

## Finish

- Headline: "The line works: you heard yourself on a real call. The call record and the echo agent's log agree." The echo agent's log shows a `/ws` request when Plivo connected; say "not known" when you could not read it.
- Built: `echo_bot.py` (delete it to undo) and the app, with their rollbacks. Stop the echo agent and the temporary link when the test is over.
- "Anyone with the temporary link can use the echo agent, which only repeats what it hears. Keep it running only while you test."
- Next: ask the Next agent question (SKILL.md): Plivo agent (`plivo-agent.md`; the link points at port 8765, so stop it and start a new one on port 8000) · My own agent ("My own agent" in `streaming.md`: its answer URL; the app and the number stay, the app is only pointed at the agent: "The app", Reuse) · Stop here.
- Docs: `plivo docs show voice-agents/audio-streaming/overview`.
