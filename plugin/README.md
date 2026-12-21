# Plivo plugin

Plivo skills for coding agents: build Plivo CX agents, connect voice agents to phone calls over SIP trunking, write Voice XML and text to speech, and run Plivo tasks from your agent.

- **plivo-cx-agents**: build, test and publish Plivo CX agents, AI conversation flows for calls and messages
- **plivo-cli**: run Plivo tasks with the Plivo CLI
- **plivo-sip-trunking**: connect LiveKit, ElevenLabs, Retell, Vapi, xAI or a self-hosted SIP stack to phone calls over Plivo SIP trunking
- **plivo-tts**: turn text into speech with Plivo voices: voices, audio files, pronunciation dictionaries, realtime
- **plivo-voice-xml**: write, check and test Plivo Voice XML
- **plivo-call-forwarding**: debug forwarded calls into a Plivo number, out of Plivo or into a SIP trunk

Install in Claude Code:

```
/plugin marketplace add plivo/plivo-cli
/plugin install plivo@plivo
```

Docs: https://www.plivo.com/docs/

## Before you start (you run these steps)

The skills drive the Plivo CLI. You install it yourself: the plugin and its skills never download or install software for you, and every install below is a step you run.

1. Install the CLI, one of:
   - Homebrew: `brew install plivo/tap/plivo`. The formula comes from the tap at https://github.com/plivo/homebrew-tap, which pins the version and the SHA-256 of each release binary.
   - A release download from https://github.com/plivo/plivo-cli/releases. Each release lists every binary's checksum in `SHA256SUMS` and signs that file with cosign, so you can check both before you run anything:

     ```bash
     cosign verify-blob SHA256SUMS \
       --signature SHA256SUMS.sig --certificate SHA256SUMS.pem \
       --certificate-identity cx-tech@plivo.com \
       --certificate-oidc-issuer https://accounts.google.com

     sha256sum --check --ignore-missing SHA256SUMS
     ```

   Windows and other options: https://github.com/plivo/plivo-cli#install
2. Sign in with your own Plivo account: `plivo login` (it opens a browser).
3. Optional, for the realtime text-to-speech test in plivo-tts: install `uv` (https://docs.astral.sh/uv/). The test is a short Python script that you run yourself in your own terminal. Its first run has `uv` fetch the pinned `websockets==15.0.1` package from PyPI.

## More skills (optional, you start it)

The CLI bundles more skills than this plugin ships, including `voice-agent` (put a voice agent on real calls) and `audio-streaming`. They are not in the plugin because they set up software on your machine: they install Python packages, clone Pipecat's example agent and download a tunnel tool. If you want one, install it yourself:

```bash
plivo skill install voice-agent
```

That copies the skill's text files from your CLI into your skills folder (`~/.claude/skills` for Claude Code): no download, no editor extension, no server. The skills in this plugin never install these two for you; they point you here.

## AI models

Some commands the skills run send your input to an AI model that writes the answer. Plivo runs these services:

- `plivo ask` and the `diagnose` commands send your question to Plivo's AI assistant. `plivo ask` can also read your account's records to answer, and `diagnose` sends the call's records along with the question. An AI model writes the answer, and Plivo runs the service. Treat its answers as evidence: the docs win where they conflict.
- Plivo CX agents (plivo-cx-agents) are AI conversation flows that run on Plivo, so what callers say reaches the AI models Plivo runs for your agent. Their test scenarios and simulated calls are written by Plivo's AI models too.
- `plivo tts speak` and `plivo stt transcribe` send your text or audio to Plivo's speech services, run by Plivo. Speech is billed per character or per second of audio, so the skills preview first and ask before a billed run.

## Data and services

The plugin ships only these skills' files: it runs no code of its own and stores nothing. The skills have your agent run the Plivo CLI on your machine, signed in with your own Plivo account (`plivo login`). Data leaves your machine only to:

- **Plivo's API**, for what you ask: reading your numbers, applications, calls and messages, building, testing and publishing your CX agents, or sending a message, placing a call or changing a number after you confirm. Plivo keeps these records under its [privacy policy](https://www.plivo.com/legal/privacy/).
- **Plivo, as CLI usage data**: each CLI request carries the CLI version, OS and architecture and the name of the command you ran (never flag values, argument values or message text) and, when you are signed in, your account's email, auth ID, region and organization membership ID. `plivo config telemetry off` turns the account part off ([Privacy](https://github.com/plivo/plivo-cli#privacy)).
- **The voice-agent platform you choose** in plivo-sip-trunking (LiveKit, ElevenLabs, Retell, Vapi, xAI or your own SIP server), so calls flow there.
- **A tunnel service, only when you test with a public link**: `plivo voice streams forward` uses localhost.run over ssh by default, or ngrok if you have it, and the plivo-voice-xml test can use your own `cloudflared` or ngrok. The tunnel carries your test traffic.
- **PyPI**, only when you run the optional realtime text-to-speech test (`uv` fetches `websockets`).
- **GitHub**: in a terminal the CLI checks GitHub's releases for a newer version at most once a day (`PLIVO_NO_UPDATE_CHECK=1` turns it off).

The skills here are copies of the skill folders in the repository's `skills/`; `make plugin-skills` refreshes them and leaves out `plivo-voice-agent` and `plivo-audio-streaming`.
