Read this when the Agent answer is "Plivo agent". Rules, card, consent wording and the Result question are in SKILL.md; the temporary link, app, link, test call and call record are in `streaming.md`; the XML is in `stream-xml.md`.

# Plivo agent: a ready-made voice agent on Pipecat

`plivo-voice-agent` is Plivo's Python package for a phone agent. It answers the call, runs the conversation and hangs up. The user picks the speech-to-text and language models and writes a short prompt; the voice is Koyal, Plivo's own, with no extra key. It needs Python 3.12 to 3.14 and Pipecat 1.18 or later (0.2.1 or later: earlier versions refuse the call's audio, which Plivo has signed over its `wss://` address since 23 Nov 2026).

It serves on port 8000: `/answer` (the answer XML, GET or POST), `/ws` (the audio) and `/health` (no signature). It refuses any request without a valid Plivo signature (403 on `/answer`, close code 1008 on `/ws`), so the temporary link is safe to leave up while you test. That check uses `PUBLIC_URL`, so it must be exactly the address Plivo calls, with no slash at the end. Never turn the check off to make a test pass.

## 1. Find Python

The package needs Python 3.12, 3.13 or 3.14 (Pipecat does not run on 3.15 yet), and `python3` may be newer or older than that. Look for an interpreter that prints one of those: try `python3.14`, `python3.13`, `python3.12` and then `python3` with `command -v <name>` and `<name> --version`, or `uv python find '>=3.12,<3.15'`. Use the first that fits and call it `<python>` below. None fits: say so, ask the user to install one (<https://www.python.org/downloads/>, or `uv python install 3.13`) and stop here until it is there. Do not install Python for them.

## 2. Models

| Header | Question | Options |
|---|---|---|
| Models | Which AI services should run your agent? You need an account and a key for each. | Deepgram + OpenAI (recommended): "Deepgram listens, OpenAI thinks, and Plivo's Koyal voice speaks." · Sarvam + OpenAI: "Sarvam listens, which suits Indian languages." · Other Pipecat services: "I'll point you to the model guide." |

- Deepgram + OpenAI: extras `deepgram,openai`; keys `DEEPGRAM_API_KEY` and `OPENAI_API_KEY`.
- Sarvam + OpenAI: extras `sarvam,openai`; keys `SARVAM_API_KEY` and `OPENAI_API_KEY`. Take the Sarvam import and settings from `plivo docs show voice-agents/audio-streaming/integration-guides/pipecat/sarvam-openai`.
- Other: `plivo docs show voice-agents/audio-streaming/integration-guides/pipecat/choose-models` lists them (if it is not found, `plivo docs search "pipecat models"`). Each service is a Pipecat extra, `pipecat-ai[<extra>]`, and its own key name.

Always `PLIVO_AUTH_ID` and `PLIVO_AUTH_TOKEN` too (the token is what the signature check uses; the ID is for the Koyal voice): their values are on the first page of the Plivo console. `PUBLIC_URL` goes on the start command (step 5), not in `.env`.

## 3. Install

Ask:

| Header | Question | Options |
|---|---|---|
| Install | Install the Plivo agent here? It makes a `.venv` folder in this project and installs the package and your model libraries. Free. | Install it · Not now |

Install it:

```bash
test -d .venv || <python> -m venv .venv                                         # the interpreter from step 1
.venv/bin/python --version                                                      # must print 3.12, 3.13 or 3.14
.venv/bin/pip install plivo-voice-agent "pipecat-ai[deepgram,openai]"        # the extras from the Models answer
.venv/bin/pip show plivo-voice-agent | grep -i '^version'                      # 0.2.1 or later
```

A `.venv` that already exists on another Python (the version line above is wrong): say so and ask before replacing it; never delete it.

Check that `.env` is in `.gitignore` (`grep -qsx '.env' .gitignore`): when it is not, tell the user to add it before they save a key; do not edit their `.gitignore`.

## 4. The agent file and the keys

Ask in plain text: "What should the agent do on a call? One or two sentences." Write `voice_agent.py` in the project folder with that as `PROMPT`. If one is there and is not this script, name it `plivo_voice_agent_app.py`. Never overwrite a file, and never call it `plivo_agent.py`: that is the package's own module name.

```python
import os
import sys

from pipecat.services.deepgram.stt import DeepgramSTTService
from pipecat.services.openai.llm import OpenAILLMService

from plivo_agent import Agent

PROMPT = """<the user's sentence>"""

# "inbound" answers calls. "outbound" places them: python voice_agent.py +<phone>
DIRECTION = "inbound"

agent = Agent(
    direction=DIRECTION,
    prompt=PROMPT,
    public_url=os.environ["PUBLIC_URL"],
    stt=lambda: DeepgramSTTService(api_key=os.environ["DEEPGRAM_API_KEY"]),
    llm=lambda: OpenAILLMService(api_key=os.environ["OPENAI_API_KEY"]),
)

if __name__ == "__main__":
    if len(sys.argv) == 1:
        agent.run()
    else:
        print("Plivo request", agent.call(sys.argv[1], from_number=os.environ["PLIVO_NUMBER"]))
```

Another model pair changes the two imports and the two `lambda` lines (step 2). The agent speaks with Koyal unless a `tts=` argument is given.

Keys: the user writes them into `.env` with an editor, never in chat. Tell them the names to add (step 2's keys); never read, print or ask for a value. Check names only, one at a time, each prints `set` or `missing`:

```bash
for k in PLIVO_AUTH_ID PLIVO_AUTH_TOKEN DEEPGRAM_API_KEY OPENAI_API_KEY; do grep -qE "^$k=.+" .env && echo "$k set" || echo "$k missing"; done
```

India: an Indian number needs KYC accepted first (`india.md`). Where the agent runs: say once, "For an Indian number, your agent must run in India."

## 5. The temporary link, then start the agent

"The temporary link" in `streaming.md`, on port 8000 (the agent starts after `PUBLIC_URL` is set, and `PORT=<n>` moves it). Pass the link on the start command as `PUBLIC_URL`, with no slash at the end: it is not a secret, and `.env` stays the user's alone. A `PUBLIC_URL=` line already in `.env` is overridden. Start the agent in the background and keep it running until the test is over:

```bash
( set -a; . ./.env; set +a; PUBLIC_URL=https://<the link> exec .venv/bin/python voice_agent.py )
```

Each new link needs this restart with the new address and the app's answer URL changed again.

The terminal prints one line when a call connects and one when it ends; the prompt and what is said are not logged.

## 6. Free checks (no call, no AI services)

1. `curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8000/health` prints 200.
2. An unsigned request is refused: `curl -s -o /dev/null -w '%{http_code}\n' -X POST "<PUBLIC_URL>/answer"` prints 403. A 200 means the signature check is off: stop and say so; do not go on.
3. A signed request passes: `plivo voice streams simulate --answer-url <PUBLIC_URL>/answer --answer-method POST --xml-only -o json` exits 0 with `result` `pass`. A profile from a browser login holds no key to sign with, so the request goes unsigned and the agent refuses it: that check is then not known, and the test call is the proof. A 403 for a signed request: `PUBLIC_URL` is not the address Plivo called, or the profile's token is another account's (`debugging.md`, "Plivo agent").

No audio probe here: it would run the user's AI services, and the test call does that anyway.

## 7. App, number and test call

- **The app:** "The app" in `streaming.md`, with `<bot>` = `plivo`, answer URL `<PUBLIC_URL>/answer`, method POST.
- **Link the number** (incoming): "Link the number" in `streaming.md`, with its preview and yes.
- **Test call:** the Call in question in SKILL.md, worded: "Call <number, in full> from your phone now and talk to the agent for 10 seconds. Plivo bills a short incoming call, and your AI services (<Deepgram and OpenAI>) bill their own usage. The voice, Koyal, bills your Plivo account." Then the Result question and "Check the call record" in `streaming.md`. A failed call is Debug in SKILL.md.

## 8. Outbound (optional)

Only when the user asked for outgoing calls or says yes to this:

| Header | Question | Options |
|---|---|---|
| Outbound | Make the agent call your phone once? It stops answering incoming calls while it does. | Yes, call me · Not now |

Yes: the Your phone question (SKILL.md) and `india.md` for an Indian phone. Then, with the user's yes to each:

1. Stop the agent. In `voice_agent.py` change `DIRECTION = "inbound"` to `"outbound"` (show the one-line change; edit it with their yes).
2. The dial command takes `PLIVO_NUMBER`, the Plivo number it calls from, inline (not a secret, and `.env` stays untouched).
3. Start the agent again (step 5), then show the command and ask the Call question (SKILL.md), then run it once:

```bash
( set -a; . ./.env; set +a; PUBLIC_URL=https://<the link> PLIVO_NUMBER=<+Plivo number> exec .venv/bin/python voice_agent.py <+phone> )      # prints Plivo's request id
```

Check the record as in "Check the call record" (`streaming.md`). To answer incoming calls again, set `DIRECTION` back and restart.

## 9. Finish

- Headline: the agent answered a real call, and the call record, the agent's log lines and the user agree; any direction not tested is "not known".
- Built: `voice_agent.py`, `.venv`, the app and the link, each with its rollback (the keys in `.env` are the user's). Stop the agent and the temporary link when the test is over.
- "The agent answers only while it and the temporary link run. A new link changes `PUBLIC_URL` on the start command and the app's answer URL."
- Going live: `go-live.md` (a stable address instead of the temporary link).
- Docs: `plivo docs show voice-agents/audio-streaming/integration-guides/pipecat/overview`.
