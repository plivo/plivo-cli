Read this when the Agent answer is "Plivo agent". Rules, card, consent wording and the Result question are in SKILL.md; the temporary link, app, link, test call and call record are in `streaming.md`; the XML is in `stream-xml.md`.

# Plivo agent: a ready-made voice agent on Pipecat

`plivo-voice-agent` is Plivo's Python package for a phone agent. It answers the call, runs the conversation and hangs up. The user picks the speech-to-text and language models and writes a short prompt; the voice is Koyal, Plivo's own, with no extra key. It needs Python 3.12 to 3.14 and Pipecat 1.18 or later (0.2.1 or later: earlier versions refuse the call's audio, which Plivo has signed over its `wss://` address since 23 Nov 2026).

Not covered: transferring the call to a person. Say so if asked; nothing in the package does it, and "Transfer to a human" in `streaming.md` is for your own agent.

It serves on port 8000: `/answer` (the answer XML, GET or POST), `/ws` (the audio) and `/health` (no signature). It refuses any request without a valid Plivo signature (403 on `/answer`, and 403 on the `/ws` upgrade), so the temporary link is safe to leave up while you test. That check uses `PUBLIC_URL`, so it must be exactly the address Plivo calls, with no slash at the end. Never turn the check off to make a test pass.

## 1. Find Python

The package needs Python 3.12, 3.13 or 3.14 (Pipecat does not run on 3.15 yet), and `python3` may be newer or older than that. Look for an interpreter that prints one of those: try `python3.14`, `python3.13`, `python3.12` and then `python3` with `command -v <name>` and `<name> --version`, or `uv python find '>=3.12,<3.15'`. Use the first that fits and call it `<python>` below. None fits: say so, ask the user to install one (<https://www.python.org/downloads/>, or `uv python install 3.13`) and stop here until it is there. Do not install Python for them.

## 2. Models

| Header | Question | Options |
|---|---|---|
| Models | Which AI services should run your agent? You need an account and a key for each. | Deepgram + OpenAI (recommended): "Deepgram listens, OpenAI thinks, and Plivo's Koyal voice speaks." · Sarvam + OpenAI: "Sarvam listens, which suits Indian languages." · Other Pipecat services: "I'll point you to the model guide." |

- Deepgram + OpenAI: extras `deepgram,openai`; keys `DEEPGRAM_API_KEY` and `OPENAI_API_KEY`.
- Sarvam + OpenAI: extras `sarvam,openai`; keys `SARVAM_API_KEY` and `OPENAI_API_KEY`. In `voice_agent.py` use `from pipecat.services.sarvam.stt import SarvamSTTService` and `SarvamSTTService(api_key=os.environ["SARVAM_API_KEY"])`. The docs page `plivo docs show voice-agents/audio-streaming/integration-guides/pipecat/sarvam-openai` is for the languages: its `from pipecat.services.sarvam import ...` line fails on Pipecat 1.18.
- Other: `plivo docs show voice-agents/audio-streaming/integration-guides/pipecat/choose-models` lists them (if it is not found, `plivo docs search pipecat models`). Each service is a Pipecat extra, `pipecat-ai[<extra>]`, and its own key name.

Always `PLIVO_AUTH_ID` and `PLIVO_AUTH_TOKEN` too (the token is what the signature check uses; the ID is for the Koyal voice): their values are on the first page of the Plivo console. `PUBLIC_URL` goes on the start command (step 5), not in `.env`.

## 3. Install

Already set up (a `.venv` where `.venv/bin/python -c "from importlib.metadata import version; print(version('plivo-voice-agent'))"` prints 0.2.1 or later, and a Python file with `from plivo_agent import Agent`): skip this step and step 4's file, say so in one line, and go on with step 4's key check. Otherwise ask:

| Header | Question | Options |
|---|---|---|
| Install | Install the Plivo agent here? It makes a `.venv` folder in this project and installs the package and your model libraries. Free. | Install it · Not now |

Install it:

```bash
test -d .venv || <python> -m venv .venv    # the interpreter from step 1
.venv/bin/python --version                 # must print 3.12, 3.13 or 3.14
```

A `.venv` that already exists on another Python (the version line is wrong): say so, never delete it and never install into it. Ask:

| Header | Question | Options |
|---|---|---|
| Folder | The `.venv` here runs a Python the package does not support. Set up the agent in a new folder instead? | New folder: "I'll make `plivo-agent/` here with its own `.venv`; your files stay as they are." · Not now |

New folder: make `plivo-agent/`, run the block above again inside it, and run every later step there (`voice_agent.py`, `.env` and `agent.log` live in it, and the keys go in that `.env`). Not now: stop here. A `.venv` on a supported Python, or none:

```bash
.venv/bin/python -m pip install "plivo-voice-agent>=0.2.1" "pipecat-ai[deepgram,openai]"   # the extras from the Models answer
.venv/bin/python -c "from importlib.metadata import version; print(version('plivo-voice-agent'))"   # 0.2.1 or later
```

These commands are for macOS, Linux and Git Bash; on Windows the venv's programs are in `.venv/Scripts/` (`python`) and not `.venv/bin/`. A `.venv` made by `uv venv` has no pip: install with `uv pip install --python .venv/bin/python "plivo-voice-agent>=0.2.1" "pipecat-ai[deepgram,openai]"`.

Check that git ignores `.env` (`git check-ignore -q .env`; in a folder that is not a git repository there is nothing to check): when it does not, tell the user to add it to `.gitignore` before they save a key; do not edit their `.gitignore`.

## 4. The agent file and the keys

Ask in plain text: "What should the agent do on a call? One or two sentences." Write `voice_agent.py` in the project folder with that as `PROMPT`. If one is there and is not this script, name it `plivo_voice_agent_app.py`. Never overwrite a file, and never call it `plivo_agent.py`: that is the package's own module name.

```python
import os

from pipecat.services.deepgram.stt import DeepgramSTTService
from pipecat.services.openai.llm import OpenAILLMService

from plivo_agent import Agent

PROMPT = """<the user's sentence>"""

# "inbound" greets as the one who was called; "outbound" greets as the caller (step 8).
DIRECTION = "inbound"

agent = Agent(
    direction=DIRECTION,
    prompt=PROMPT,
    public_url=os.environ["PUBLIC_URL"],
    stt=lambda: DeepgramSTTService(api_key=os.environ["DEEPGRAM_API_KEY"]),
    llm=lambda: OpenAILLMService(api_key=os.environ["OPENAI_API_KEY"]),
)

if __name__ == "__main__":
    agent.run()
```

Another model pair changes the two imports and the two `lambda` lines (step 2). The agent speaks with Koyal unless a `tts=` argument is given. A different voice, such as ElevenLabs, is that argument, not a SIP platform: add the `elevenlabs` extra to the install, the keys `ELEVENLABS_API_KEY` and `ELEVENLABS_VOICE_ID` (the voice id is in the user's ElevenLabs account), and in `voice_agent.py` the import `from pipecat.services.elevenlabs.tts import ElevenLabsTTSService` and one more argument to `Agent`:

```python
    tts=lambda: ElevenLabsTTSService(
        api_key=os.environ["ELEVENLABS_API_KEY"],
        settings=ElevenLabsTTSService.Settings(voice=os.environ["ELEVENLABS_VOICE_ID"]),
    ),
```

`voice_id=` still works on Pipecat 1.18 but is deprecated.

Keys: the user puts them in the environment or writes them into `.env` with an editor, never in chat. Tell them the names to add (step 2's keys); never read, print or ask for a value. Check names only, one at a time, in either place; each prints `set` or `missing`:

```bash
for k in PLIVO_AUTH_ID PLIVO_AUTH_TOKEN <the Models answer's keys, plus ELEVENLABS_API_KEY and ELEVENLABS_VOICE_ID with `tts=`>; do if [ -n "$(printenv "$k")" ] || grep -qsE "^$k=.+" .env; then echo "$k set"; else echo "$k missing"; fi; done
```

India: an Indian number needs KYC accepted first (`india.md`). Where the agent runs: say once, "For an Indian number, your agent must run in India."

## 5. The temporary link, then start the agent

"The temporary link" in `streaming.md`, on port 8000 (the agent starts after `PUBLIC_URL` is set, and `PORT=<n>` moves it): Cloudflare or ngrok only, because `streams forward` serves its own XML and not this agent's `/answer`; skip its "Check through the link", step 6 replaces it. Pass the link on the start command as `PUBLIC_URL`, with no slash at the end: it is not a secret, and `.env` stays the user's alone. A `.env` is loaded only when it exists; names already in the environment are kept, and a name in both takes the `.env` value. A `PUBLIC_URL=` line in `.env` is overridden. The echo test's link (port 8765) cannot be reused: stop it and start a new link on port 8000. Start the agent in the background, into a log, and keep it running until the test is over:

```bash
( [ -f .env ] && { set -a; . ./.env; set +a; }; PUBLIC_URL=https://<the link> exec .venv/bin/python voice_agent.py ) > agent.log 2>&1 &
grep -c "Uvicorn running" agent.log        # 0 (exit 1) until it is up, then 1: run it again every few seconds; still 0 after 30 seconds: read agent.log, see debugging.md
```

Each new link needs this restart with the new address and the app's answer URL changed again.

The log has one `Call <id> connected` line when a call connects and `Call ended` when it ends; the prompt and what is said are not logged. After the test call, `grep -cE 'Call [^ ]+ connected' agent.log` should print 1. `agent.log` holds call IDs: say so, and offer to delete it with the rest at the end.

## 6. Free checks (no call, no AI services)

1. `curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8000/health` prints 200.
2. An unsigned request is refused: `curl -s -o /dev/null -w '%{http_code}\n' -X POST "<PUBLIC_URL>/answer"` prints 403. A 200 means the signature check is off: stop and say so; do not go on.
3. A signed request passes: `plivo voice streams simulate --answer-url <PUBLIC_URL>/answer --answer-method POST --xml-only -o json` exits 0 with `result` `pass`. A profile from a browser login holds no key to sign with, so the request goes unsigned and the agent refuses it (the CLI prints `fail` on `answer_url`, with a hint that the profile "holds no account key"): that is not a failure of the agent. Report it as not known, do not fix or retry it, and offer one real test call (step 7) as the proof. A 403 for a signed request: `PUBLIC_URL` is not the address Plivo called, or the profile's token is another account's (`debugging.md`, "Plivo agent").

No audio probe here: it would run the user's AI services, and the test call does that anyway.

Version 0.2.2 and later can also run checks 1 to 3 before any link exists: start the agent with `PUBLIC_URL=http://127.0.0.1:8000` (it then streams over `ws://` and accepts that signed address) and use `http://127.0.0.1:8000/answer`. Restart it with the link's `PUBLIC_URL` afterwards.

## 7. App, number and test call

- **The app:** "The app" in `streaming.md`, with `<bot>` = `plivo`, answer URL `<PUBLIC_URL>/answer`, method POST.
- **Link the number** (incoming): "Link the number" in `streaming.md`, with its preview and yes.
- **Test call:** the Call in question in SKILL.md, worded: "Call <number, in full> from your phone now and talk to the agent for 10 seconds. Plivo bills a short incoming call, and your AI services (<the services from the Models answer>) bill their own usage. The voice, Koyal, bills your Plivo account." Then the Result question and "Check the call record" in `streaming.md`. A failed call is Debug in SKILL.md.

## 8. Outbound (optional)

Only when the user asked for outgoing calls or says yes to this:

| Header | Question | Options |
|---|---|---|
| Outbound | Make the agent call your phone once? Until you switch it back, an incoming caller hears the outgoing greeting. | Yes, call me · Not now |

Yes: the Your phone question (SKILL.md) and `india.md` for an Indian phone. Then, with the user's yes to each:

1. Stop the agent. In `voice_agent.py` change `DIRECTION = "inbound"` to `"outbound"` (show the one-line change; edit it with their yes), and start it again (step 5). The call itself is placed with the CLI, so the agent needs no phone number.
2. Run the readiness check, `plivo voice streams readiness --from <+Plivo number> --to <+phone> --answer-url <PUBLIC_URL>/answer --answer-method POST --xml-only -o json` (`streaming.md`, "Readiness"), and fix every `fail`, except the unsigned 401 or 403 on `answer_url` of a browser login (not known, as in step 6, check 3). An Indian caller ID can only call Indian numbers (`india.md`).
3. "Plivo calls the user" in "Test call" (`streaming.md`): preview `plivo voice calls make --from <+Plivo number> --to <+phone> --answer-url <PUBLIC_URL>/answer --answer-method POST --dry-run`, ask the Call question (SKILL.md), then run it once with `--yes`. Never run it again after a timeout, an error or a call the user missed: a second run is a second billed call, so ask the Call question again first. Find the call instead: `plivo voice calls list --to <+phone> --limit 5 -o json`, take the one placed after the noted time, then "Check the call record" (`streaming.md`).

To answer incoming calls again, set `DIRECTION` back to `"inbound"` and restart.

## 9. Finish

- Headline: the agent answered a real call, and the call record, the agent's log lines and the user agree; any direction not tested is "not known".
- Built: `voice_agent.py`, `.venv`, `agent.log`, the app and the link, each with its rollback (the keys in `.env` are the user's). Stop the agent and the temporary link when the test is over.
- "The agent answers only while it and the temporary link run. A new link changes `PUBLIC_URL` on the start command and the app's answer URL."
- Going live: `go-live.md` (a stable address instead of the temporary link).
- Docs: `plivo docs show voice-agents/audio-streaming/integration-guides/pipecat/overview`.
