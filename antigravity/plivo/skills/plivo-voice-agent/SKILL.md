---
name: plivo-voice-agent
description: "Puts a voice agent on real phone calls with Plivo, using the Plivo CLI, for India and US accounts. Shows the setup status first (KYC for India, a voice number), files KYC and rents a number when one is missing, then asks how the agent connects: Audio Streaming (the Stream XML element) for the Plivo agent (the plivo-voice-agent package on Pipecat), your own agent (its answer URL is checked) or an echo test, or SIP trunking (Zentrunk) to LiveKit, ElevenLabs, Vapi, Retell or another platform. Runs the India checks (KYC, series, consent, calls kept in India). Covers test calls, readiness, go-live, transfer to a human, a number kept at another provider, and failing calls (7011, 8011, 4010 on streams; 4090, 4170, 4590 on trunks). Use for connect my bot to a phone number, Plivo with Pipecat, LiveKit or Vapi, caller hears nothing, why did this call fail, am I ready for production. Not for IVR, call-flow XML or forwarding (plivo-voice-xml) or audio files (plivo-tts)."
license: Apache-2.0
---

# Plivo voice agent: connect a voice agent to phone calls

From "I have (or want) a voice agent" to a Plivo number that reaches it, then go-live. Two paths: Audio Streaming (the Plivo agent, your own agent or an echo test) or SIP trunking.

Covers India (an INR organisation, Indian numbers) and the US (a USD organisation, US numbers). For any other country say so and point to `plivo docs search voice agent`.

This file asks the questions, keeps the card and picks the path. Read a `references/` file only when the Route table sends you there. A missing file means an incomplete install: ask the user to run `plivo skill install voice-agent`.

## Rules for every step

- Use the CLI for every Plivo step, `-o json` to read values. `plivo <command> --help` wins on flags. Never invent a flag, hangup code, host or IP. A missing command means an older CLI: ask the user to run `plivo upgrade`.
- Every write is two commands, in every file: first with `--dry-run`, show the preview; after the user agrees, the same command with `--yes` in place of `--dry-run`; then read the result back. A yes to a group (sip.md "Create") covers each later preview that matches it; one that differs needs a new yes.
- Money: Plivo bills number rent and calls (encrypted SIP calls cost extra per minute); a test can also cost on the user's platform or AI services. Before each billed step, check `cash_credits` (`whoami`), say what is billed and by whom, and ask. Show a price only for a number being rented. Never quote call prices or latency figures.
- "No phone call" is not "free": `streams test`, a full readiness run or `streams simulate` without `--xml-only` sends audio the agent's AI services may bill. Ask the Readiness question once, before the first; one audio probe per setup (`streaming.md`). The echo test has no AI services: no question, and its probes are free (`echo-test.md`).
- Never run `plivo login` (the user does). Never read, print or ask for an API key or password: the user writes them into `.env` with an editor; check key names only. A key or password pasted into the chat: do not repeat it, store it or use it; say it is exposed, ask them to rotate it and to put the new one in `.env` themselves.
- Before moving a number to an app or trunk (incoming), record its current `application` from `plivo numbers get <number> -o json`. That is the rollback. `numbers update` cannot put back an empty `application`: say so before you move it. Outgoing only moves nothing: no rollback.
- Never turn off a signature check to make a check pass, on the agent or on the endpoint. A refused test is a finding: read its hint and fix the cause (the token, `PUBLIC_URL`, the signing form). The one exception is an unsigned refusal on a browser login: that is not known (Debug).
- Report only what you saw: checked, not known, or failed. A call worked only when the record, the agent's or platform's log and a person who heard it agree.
- Keep the user's own agent as it is: code, platform, speech-to-text, model and voice, unless they pick Plivo TTS ("Reply voice" in `streaming.md`). Otherwise this skill only connects calls.

## Talking to the user

- Use your agent's question tool (AskUserQuestion in Claude Code: up to 4 questions per call; it adds "Other"). Without one, a numbered list with "Other".
- Every question has 2 to 4 options, written here or in the reference file. Never make up a question or options. Free text only for the user's own data (a phone, a URL, a port, a SIP address): offer the pre-check's finds as options and end the question with "Type it in Other."; never an option that only says "I'll type it" (one answer must do). Nothing to offer: ask in plain text.
- An answer outside the options, or "none of these": map it to the nearest option, say which, and confirm once. A refusal ("no", "not now"): hold only the steps that depend on it, go on with the rest, and do not ask the same question again.
- One option left after the filters: do not ask; say it in one line and go on. Where a step names a default, use it and say so.
- "Skip all questions", "just do it": give one plan (each step, which are free, which are billed), take one yes for the free steps together, and still ask the call direction, every billed step, every number move and any India filing.
- Ask only what you do not know. Never pre-pick a call direction or a yes to spending.
- Say "voice agent", not "bot". Keep out of questions: dry-run, E.164, WebSocket, trunk, URI. One or two short sentences: what happens, what it changes or costs.
- Mask numbers: `+91 22XX XXX0 75`, `+91 98XX XXX0 45`, `+1 415 XXX 0142`. Show one in full only where the user must dial or type it. Name apps and trunks by name, never by ID.

## Start here

### Entry router (no command: read the message first)

Classify what the user wrote; ask only when two rows fit, with the Start question (header Start).

| The message is | Do |
|---|---|
| A question about how something works: no call to look at, nothing to set up | Answer from `plivo docs search <terms>` and `plivo docs show <path>`. No pre-check, no status card. Offer setup only if they asked how to do it. |
| A failing call, a call ID or a hangup code | Debug (below), after pre-check steps 1 and 2. A bare code with no call to look at: skip the pre-check, ask the Setup question (Debug step 1) and read the matching table in `debugging.md`. |
| "Test what I have" or "is it ready" | The pre-check and the status. A number already on a `<Stream>` app or a trunk: Readiness for it (`streaming.md` or `sip.md`), Build not asked. None found: ask Build. |
| "Carry on", "where were we", a setup started earlier | The pre-check and the status (step 5 finds the apps and trunks, step 6 the agent project): tick what exists and go to the first stage not done. Ask Build only if no path is found. |
| A new build, or nothing clear | The pre-check, the status, then Build. |

Start: "What do you want to do?" · Learn how it works · Fix a failing call · Test what I have · Build something new.

### Pre-check (read-only, free, before any question except Start)

1. `plivo --version`. Missing: ask the user to install it (`references/setup.md`).
2. `plivo auth whoami -o json`. Exit 2: ask the user to run `plivo login` themselves. Note `cash_credits`. At 0 or less read `billing_mode` in `plivo account get -o json`: `prepaid` means billed steps wait for a recharge (`setup.md`, "Credit"), say so now; anything else, or missing, is not known (a postpaid account can show 0): say that and go on. Free steps go on either way. Then `data.meta.currency` from `plivo account usage -o json`: **INR = India, USD = US**. Another currency: say this skill covers India and the US, point to the docs, stop. Empty: use the country of the account's voice numbers; none either: ask "Where is your Plivo account?" (header Country) · India · United States.
3. `plivo numbers list --services voice -o json`, then `plivo numbers get <number> -o json` for each (at most 5): city, country, and what it points at (app, trunk or nothing). Keep numbers of the account's country.
4. India only. An Indian number on the account passed KYC when it was rented, which is not proof of today's status. Before linking it or placing any call (the user's own phone included) check it now: `plivo numbers compliance list --country IN --status accepted -o json`, then `plivo numbers compliance get <compliance_id> --expand linked_numbers -o json` to see the number is on an accepted row. Any other status (`submitted`, `rejected`, `suspended`, `expired`) or no row: not done, do not link or call; local work goes on. Next step by status (`india.md`, check 2): `submitted` keep polling; `rejected` fix and `compliance update`; `suspended` upload proof on the console UCC dashboard; `expired`, `draft` or no row: the KYC question, or Plivo support if it should still be valid. No Indian number on the account: any accepted row means KYC is done.
5. `plivo account applications list -o json` and `plivo sip trunks list --all -o json`, so nothing is built twice.
6. In the project folder: a Plivo agent project (`from plivo_agent import Agent` in a Python file, or `plivo-voice-agent` in `requirements.txt` or `pyproject.toml`), a Pipecat or LiveKit project, a Vapi or Retell config, an answer route (`/answer`, `/plivo`, Pipecat's `server.py`), a variable with the agent's address (such as `AGENT_URL`). Names only, never a value.

A call ID, a hangup code or "my call fails": run steps 1 and 2 only and go to **Debug**. A question that only needs the docs: skip the pre-check and the card. Otherwise, whatever else the user asked, print the status first:

```
Your setup
☑ 1. KYC accepted
☑ 2. Number: +91 22XX XXX0 75, Mumbai (+1 more)
☐ 3. How will you build your agent?
```

- US: leave out the KYC line and number the rest 1 and 2.
- India, KYC not done: step 1 is next, by its status (pre-check step 4). No application at all: the KYC question first, then "KYC from the CLI" in `india.md`. Any other status: its next step there, never a new filing. While it is under review, go on with Build and the agent check.
- No voice number: step 2 is next. Rent one (`setup.md`, "A new number"), with the price and a yes. India: only after KYC is accepted. Not when a number kept at another provider comes over SIP: it needs none (`external-numbers.md`): "☑ 2. Number: yours, at <provider>".
- A number already on an app whose answer XML has `<Stream>` (`plivo voice streams simulate --answer-url <url> --answer-method <method> --xml-only -o json`, free: it fetches the answer URL as Plivo does and checks the XML, no call), or on a trunk: show it under the status ("Now: Audio Streaming, on <app>" or "SIP trunking, <trunk>") and go straight to Readiness for it (`streaming.md` or `sip.md`). Ask Build only if the user wants to change it or add a path (the change table below).
- Steps done: tick them, then ask Build (skip it only for a number that already reaches an agent or a trunk, above). When the message names a platform, mark SIP trunking "(recommended)". ElevenLabs, or another voice service, named as the voice of the agent is not a platform to connect: it is the agent's voice (`tts=`, `plivo-agent.md`).

| Header | Question | Options |
|---|---|---|
| Build | How will you connect your voice agent to calls? | Audio Streaming: "Plivo sends the call's audio to your WebSocket. For Pipecat or your own code." · SIP trunking: "Plivo sends the call to a voice platform such as LiveKit, ElevenLabs, Vapi or Retell." |

Audio Streaming, then ask Agent, unless the user already chose (they named an agent's address, asked for the echo test or for the Plivo agent). A project found on disk (pre-check step 6) only sets which option is "(recommended)", a Plivo agent project marking Plivo agent:

| Header | Question | Options |
|---|---|---|
| Agent | What should answer the calls? | Echo test: "A tiny test agent repeats what you say. No AI, no keys. It proves the line works." · Plivo agent: "Plivo's ready-made voice agent on Pipecat. You pick the AI services and write a short prompt." · My own agent: "Plivo sends the call to the agent you already have." |

Echo test: `echo-test.md`, then the link, app and test call in `streaming.md`. After a pass, ask:

| Header | Question | Options |
|---|---|---|
| Next agent | The line works. Which agent should answer calls next? | Plivo agent · My own agent · Stop here |

Plivo agent: `plivo-agent.md`. My own agent: "My own agent" in `streaming.md`.

SIP trunking: ask Calls (below) first, then the platform and its SIP address (`sip.md`), create the trunks, route the number to them, test, and go live.

Ask these only when not known, and only when a test call is about to be set up (SIP: Calls before building trunks, which depend on it):

- **Calls:** "Which calls should go through Plivo?" · Incoming: "People call your agent." · Outgoing: "Your agent calls people." · Both. (Try a call answers it for an own agent.)
- **Number**, with Calls, when the account has two or more: "Which number should your voice agent use? Nothing changes on it until you say yes." · Up to two numbers: "<masked>: <city>. Now used by <app or trunk>." or "… Not used by anything now." · Rent a new number. With Vapi already chosen, add "Not available on Vapi" to every Indian number.
- **Your phone**, for an outgoing test: "Which phone should the test call ring? Type its number in Other." · <phone given earlier, masked> · Stop here (none given: plain text). Reuse it later. India: an Indian phone; US: a US phone.
- **Purpose, Series** (India, only before calls to anyone but the user): `india.md`. Where the agent runs is never asked: say once, where it matters, "For an Indian number, your agent must run in India." (`india.md`, check 4).

## What I know so far

Print it after the Agent answer (SIP: after Build; a path found and not rebuilt: after the status), after the call record in Debug, when the path, a number or the direction changes, and before the first billed step (unless only Done and Next changed). Else one line: "Updated: Calls: outgoing → both (you said)". Each line names its source; no evidence says "not known".

```
What I know so far
Account:   <account name> (<abcd…wxyz>) · credit above 0 (0 on a postpaid account: not known) · <INR: India | USD: US> (checked)
Number:    <masked>, <city>, now on <app or trunk>          (your account; one line per number)
India:     <KYC · purpose · series>                         (checked / not known)
Build:     <Audio Streaming: Plivo agent, own agent or echo test | SIP: <platform>> → <reference file>
Calls:     <incoming | outgoing | both | not asked yet>      (you said)
Done:      <steps>                        Next: <step>
Built:     <apps, trunks, numbers rented, agent folder, each with its rollback>
Approved:  <each yes: what it covered, for which number, direction and target>
```

## Route

| What you know | Path | Read next |
|---|---|---|
| Build: Audio Streaming | Streaming | `references/streaming.md` (`stream-xml.md` for the XML, audio messages, callbacks, signatures) |
| Agent: echo test (no agent, no keys) | Echo test | `references/echo-test.md`, then `streaming.md` for the link, app and test call |
| Agent: Plivo agent | Plivo agent | `references/plivo-agent.md`, then `streaming.md` for the link, app and test call |
| Build: SIP trunking | SIP | `references/sip.md` |
| KYC or number missing | Setup | `references/setup.md`; India: `references/india.md` |
| A call failed, or a code or call ID given | Debug | `references/debugging.md` |
| A number at another provider (can't port it) | External number | `references/external-numbers.md` |
| Transfer to a human | Transfer | "Transfer to a human" in `streaming.md`; SIP platforms: `sip.md`. Not for a Plivo agent: `plivo-agent.md` says why |
| "It works, is it ready?" | Readiness, read-only | "Readiness" in `streaming.md` or `sip.md`, then `go-live.md` |
| India | Add the India checks | `references/india.md`, before renting, linking or any call |
| Calls are outgoing or both | Outbound checks | "Outbound" in `references/go-live.md`, before the first call to anyone but the user |
| Speech-to-text or model of the user's own agent | (none) | Keep the user's services |
| Voice of the user's own agent: Plivo TTS (Koyal) | Streaming | "Reply voice" in `streaming.md` (the Plivo agent already speaks with Koyal) |

Say in one sentence which path and why.

Direction changes what you build:

- **Incoming:** the number points at the agent: an app with the agent's answer URL (streaming), or an incoming trunk (SIP).
- **Outgoing only:** no app, link, incoming trunk or routing. Streaming places the call with the agent's answer URL; on SIP the platform calls through an outgoing trunk. Caller ID: a number on this account.
- **Both:** test incoming first, then outgoing.
- **INR account:** calls reach Indian phones only. USD: this skill tests US phones; other destinations, `setup.md` "Geo permissions" and the docs.

Stop and ask when one of these applies:

- Vapi with an INR account (header Vapi): "Vapi has no India servers, so Indian numbers won't work. What now?" · Pick another platform: "LiveKit and ElevenLabs can run in India." · Use Audio Streaming: "Your own code, run in India."
- xAI with outgoing calls (header xAI): "xAI takes incoming calls only. What would you like to do?" · Incoming only on xAI · Pick another platform for outgoing.
- Retell, incoming only: Retell needs the outgoing details to import a number. Build them, say why; not a yes to an outgoing call.
- Any India check failed: do not link or call. Renting needs only accepted KYC; where the agent runs is said, never asked, and never blocks. One exception: a Series mismatch where the user picked "Test now on my own phone" allows calls to that phone only. Local work can go on.

## When the user changes an answer

1. Update the card, mark the line "(changed)", print it as the card section says.
2. Say in one line what changes and what stays: "Got it, outgoing too. That adds a caller-ID check. Nothing you set up is lost."
3. Stop work that no longer applies. Redo only this:

| Changed | Redo | Keep |
|---|---|---|
| Calls (direction) | Direction rules; outbound checks; SIP: outgoing trunk and login; India: Purpose | Number, agent, app or incoming trunk |
| Purpose (India) | The checks in `india.md` | Everything built |
| Number swapped | Vapi stop, number check, rollback record, India checks, link or route | Agent and path |
| A second number ("also") | For the new number only: Vapi stop, number check, rollback, link or route, a new yes. Add a card line | The first number and its setup |
| Build (streaming ↔ SIP) | Move the number back (rollback) then start the new path at its first step | Account, credit, number, KYC |
| Platform (one to another) | Platform check and plan in `sip.md`: hosts and logins differ | Number, India results |
| Agent (echo test, Plivo agent, own agent) | The temporary link on the new agent's port; the app's answer URL (`streaming.md`, "The app": Reuse repoints it, a new `<bot>` name creates one and re-links the number, each with its own yes); that agent's checks | Number, account, KYC |
| A second path next to a working one | The new path on its own app or trunk; a second number, or a yes to move this one, with its rollback record | The working path as it is |
| Account | Pre-check, status, rollback | The user's answers |

4. Never delete what you built without asking. Keep it under "Built" with its rollback; offer cleanup separately, with a preview.
5. A yes (billed or not: a link, a route, a call) covers one number, direction and target. A test call goes to the user's own phone only, one call per yes: never a list, a loop or another person (`go-live.md`, "Outbound"). The one exception is the leg a transfer test makes to the person the user names (`streaming.md`, "Transfer to a human"), with its own billing line. After a change, a yes, an answer and a passing check stand for every part the change does not touch; never re-ask an answered question.

## The stages

Track these as tasks; one is done only when its check passes. Skip work already done, not checks. Outgoing only: skip stage 4.

1. Account, credit and (India) KYC (`setup.md`; `india.md`)
2. Number: pick or rent, record the rollback (`setup.md`)
3. Agent side: the Plivo agent (`plivo-agent.md`), own agent, link and app (`streaming.md`), or platform, plan and trunks (`sip.md`)
4. Connect the number: link it to the app, or route it to the incoming trunk
5. Readiness (`streaming.md` or `sip.md`), then the test call: say what is billed, ask, place it, ask Result. Test questions, reused later:
   - Incoming: "Call <number, in full> from your phone now and talk for 10 seconds. Plivo bills a short incoming call<, and your AI services or <platform> may too>." (header Call in) · I called · Not now
   - Outgoing: the Your phone question. Then: "Call <masked phone> now? Answer and talk for 10 seconds. Plivo bills a short call<, and your AI services or <platform> may too>." (header Call) · Call me · Not now. On SIP the user starts this call from the platform.
6. Check the call record (`streaming.md` or `sip.md`)
7. Finish and report

Result question, after every test call: "Did your voice agent talk with you?" (header Result) · Yes, it worked · Slow or choppy · Silence · The call did not connect. A connected call is not proof. The echo test asks "Did you hear your voice repeated?" instead (`echo-test.md`).

Readiness question, own agent on streaming, before the first audio probe: "Run the full check? It connects to your agent and sends a short test sound, which can use its AI services. No phone call." (header Readiness) · Run it · Skip it. Not for the echo test (no AI services), the Plivo agent (its free checks, then the test call: no separate audio probe) or SIP readiness (no audio probe).

## Debug

1. With a call ID, read the record first (free): `plivo voice calls get <call_uuid> -o json`, else `plivo sip calls get <call_uuid> -o json`. The one that answers gives the kind of call, number, direction and code. Print the card. Found in neither, or no call ID: "Which kind of call" in `debugging.md`. With only a code and no number, ask: "How does this agent connect?" (header Setup) · Audio Streaming · SIP trunking.
2. Read only the matching table in `references/debugging.md` (the Plivo agent table first, when that agent answered): the two reuse codes (4010 differs on streams and trunks).
3. Records and `--xml-only` checks need no yes; an audio probe needs the Readiness question. Stop at the first step whose evidence explains the failure; the call debugger only when nothing does. XML read now shows today's setup, not the call's: say so.
4. Say what the evidence shows, who must fix it (the user's code, the platform, or Plivo) and the fix. Ask "What next?" (header Fix) · Help me fix it now: "I'll pick up the setup from the broken step." · I'll fix it myself · Ask Plivo support. On "Help me": print the status, ask what is unknown, then follow the Route table from the failed stage. No new test call until the failed part passes, and then only with a new yes. A test call the user missed or did not answer is a failed attempt too: a retry is a new billed call, so ask the Call question again. A refusal of an unsigned request on a browser login is not known, not a failure (`streaming.md`, "Check it", step 1): one real test call is the proof.

## Finish and report

If an incoming number came from another app or trunk, ask "Done testing. What should happen to <masked number>?" (header Finish) · Keep it on the voice agent · Switch it back to <old name>. Then report:

- What worked, which direction, and that record, log and user agree; any direction not tested.
- Each number and city; app or trunks by name; "previously on <old name>". Costs: only a number rented in this run.
- Built: each thing created, and the command that undoes it.
- Not known: every check you could not show. Next: open go-live items (`go-live.md`).

## When this skill does not have the answer

`plivo docs search <terms>` (words, not a quoted phrase: it ranks pages by how many words match, and a quoted phrase must match exactly as written), then `plivo docs show <path> -o table`. If `plivo docs` fails, do not run it again: read `https://www.plivo.com/docs/<path>.md` (the same path) instead. Then `plivo ask "<question>"` (sees the account; small rate limit shared with `diagnose`; the docs win). Then Plivo support (<https://support.plivo.com>) with the call ID and UTC time.

Other skills: `plivo-voice-xml` for menus, call-flow XML and forwarded calls; `plivo-tts` for audio files and for the voice of an agent ("Reply voice" in `streaming.md`); `plivo-cli` for anything else in Plivo.
