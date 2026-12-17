Read this when the user's number is with another provider and cannot be ported to Plivo (SKILL.md Route: "A number at another provider"). Rules, card and consent wording are in SKILL.md. Source: `plivo docs show voice/use-cases/connect-external-numbers`.

# A number at another provider (connect external numbers)

The provider keeps the number and sends its calls to a Plivo app in one of two ways. Either way the call ends at the app: Plivo requests its answer URL, and the XML (a `<Stream>` for the voice agent, `stream-xml.md`) runs as on any incoming call.

India: the docs page says nothing about Indian numbers. This file is documented for the US: for an INR account say so, and send the user to Plivo support (<https://support.plivo.com>) before building it for an Indian number.

| Header | Question | Options |
|---|---|---|
| Provider | What can your current provider do with calls to that number? | Forward them to another number: "Option 1, quick, costs a bit more." · Send them to a SIP address (recommended): "Option 2, cheaper and faster." · Not sure |

Not sure: say "Ask your provider whether it can send calls to a SIP address (look for SIP termination, SIP forwarding or an external SIP destination). If it can only forward to a phone number, use Option 1." Then ask Provider again when they know.

## Option 1: forward to a Plivo number

Three call legs (caller to provider, provider to the Plivo number, the Plivo number's incoming call): more cost and delay than Option 2, but any provider that forwards can do it, and no SIP is needed.

1. A voice Plivo number: one the account has, or rent one (`setup.md`, "A new number", with the price and a yes).
2. Point it at the voice agent: the app and "Link the number" in `streaming.md` (each with its preview and yes). On SIP trunking, route it to the incoming trunk (`sip.md`, section 5).
3. The user sets forwarding in the provider's dashboard ("call forwarding", "auto-forward" or "external destination") to the Plivo number, in full.
4. Test: "Test the call" below, from a third phone (neither the external number nor the Plivo number). It should ring through to the Plivo number and reach the agent; filter the record lookup with `--to <Plivo number>` too.

A forwarded call that fails or arrives without `ForwardedFrom`: the call-forwarding skill (`plivo skill install call-forwarding`), case A.

## Option 2: direct SIP to the app (recommended)

The provider sends each call as a SIP INVITE to the app's SIP address. Plivo accepts it only after SIP authentication on the app: with none set, Plivo answers the provider's calls `486 Busy Here`.

No Plivo number is needed: do not rent one for this route (only a later transfer to a phone number needs one, below). The call ends at an app, so the agent runs on Audio Streaming: if Build is not known, say so in one line and do not ask it. Then the Agent question and its check (`streaming.md`), without Try a call; "The app" there gives the app. A Plivo agent (`plivo-agent.md`) or the echo test (`echo-test.md`): do its steps up to the free checks, create only the app ("The app"), and come back here: skip "Link the number" and its test call, this file's test replaces them. Readiness: `plivo voice streams simulate --answer-url <the app's answer URL> --answer-method <method> --xml-only -o json` (`streams readiness` needs a Plivo number).

1. **The app's SIP address.** It has the form `sip:<app_id>@app.plivo.com`. Read it from `sip_uri` in `plivo account applications get <app_id> -o json` (the voice agent's app; create it first if needed, `streaming.md` "The app"). In the Plivo console: Voice > Applications shows the `app_id`.
2. **SIP authentication on the app.** The CLI has no command to create the IP list or the login (a CLI gap): use `plivo api` with the fields the docs give. Assigning it to the app is `plivo account applications update`. Each as a preview, then the same with `--yes` in place of `--dry-run`. Ask:

| Header | Question | Options |
|---|---|---|
| SIP login | How does your provider send its calls? | From fixed IP addresses: "Plivo accepts calls only from those addresses." · With a username and password: "For a provider whose IP addresses change." · From a shared platform: "Both checks, for providers on shared IP addresses or carrier-grade NAT." |

   **Fixed IP addresses (`ip_acl`).** The user gives the provider's outbound SIP IP addresses (free text, from the provider).
   ```bash
   plivo api POST /SipAuth/IpAccessControlList/ --body '{"name":"External Provider"}' --dry-run          # returns ip_acl_uuid
   plivo api POST /SipAuth/IpAccessControlList/<ip_acl_uuid>/Entry/ --body '{"ip":"<provider IP>","cidr_prefix":32,"description":"Provider SIP outbound"}' --dry-run
   plivo account applications update <app_id> --sip-auth-type ip_acl --ip-acl <ip_acl_uuid> --dry-run
   ```
   **Username and password (`credential`).** Username 3-64 characters (letters, digits, `.`, `_`, `-`); password 8-128 characters with at least one uppercase letter, one lowercase letter and one digit. The user writes the password into `.env` as `SIP_AUTH_PASSWORD` with an editor (check the name only). The `--dry-run` preview, `--explain` and `--log-level debug` print the request body with the password masked; still preview with a placeholder, then send the real one from `.env` with `--yes`:
   ```bash
   plivo api POST /SipAuth/Credential/ --body '{"username":"external-provider","password":"<from .env>"}' --dry-run
   ( set -a; . ./.env; set +a; printf '{"username":"external-provider","password":"%s"}' "$SIP_AUTH_PASSWORD" | plivo api POST /SipAuth/Credential/ --body @- --yes -o json )   # returns credential_uuid
   plivo account applications update <app_id> --sip-auth-type credential --credential <credential_uuid> --dry-run
   ```
   **Shared platform (`ip_acl_and_credential`).** Both of the above, then `--sip-auth-type ip_acl_and_credential` with both `--ip-acl` and `--credential` on the app. An IP list alone is not enough on carrier-grade NAT or a shared-IP platform.

   Before each `--yes`, one question covers the group: "Set up SIP login on <app name>? Free; it changes who can send calls to this app." (header SIP setup) · Set it up · Not now. Check: `plivo api GET /Application/<app_id>/ -o json` shows the `sip_auth_type`. The docs' "SIP Authentication" page covers each mode: `plivo docs show voice/concepts/sip-authentication`.
3. **The provider's side.** Send the user this list for whoever configures the number at the provider. For each call to the external number, their system must:
   - Send the INVITE to `sip:<app_id>@app.plivo.com` with that address as the Request-URI. Plivo finds the app from the Request-URI, not the To header. A phone number in the Request-URI skips authentication silently; one not on the Plivo account fails the call.
   - IP list: send from the IP addresses in the list. Credentials: answer Plivo's `407` challenge with the username and password.
   - Let Plivo's traffic through its firewall: the SIP phones addresses (signalling) and the RTP media servers (audio), `plivo docs show voice/concepts/firewall-network-configuration`.
4. **Test.** "Test the call" below. In the Plivo console: Voice > Logs > Calls also shows whether it arrived. The answer URL request should carry `SIPAuthType` (`ip_acl`, `credential` or `ip_acl_and_credential`), `SIPAuthUser` (credentials only) and `SIPSourceIP`: ask the user to check their server's log. No `SIPAuthType` means authentication did not run, most often a phone number in the Request-URI.

Ten failed authentication attempts from one IP address lock that address out. Adding it to the IP list afterwards does not clear an active lockout.

On a direct SIP call the caller is a SIP address, not a phone number. A transfer to a phone number (`streaming.md`, "Transfer to a human") needs `callerId` on `<Dial>` set to a Plivo number the user rents, or it fails with 3030.

## Test the call

1. Note the UTC time now (the record lookup starts from it), check `cash_credits` (`plivo auth whoami -o json`), print the card.
2. Ask: "Call <external number, in full> from your phone now and talk for 10 seconds. Plivo bills a short incoming call, your provider may bill its part<, and your AI services may too>." (header Call in) · I called · Not now. Option 1: a phone that is neither number.
3. Wait for the call to end: `plivo voice calls list --live -o json` every 10 seconds until the new call is gone (or 2 minutes).
4. The Result question (SKILL.md).
5. The record: `plivo voice calls list --direction inbound --since "<UTC time from step 1>" --limit 5 -o json` (Option 1: add `--to <Plivo number>`), then `plivo voice calls get <call_uuid> -o json`. Pass rules: "Check the call record" in `streaming.md`. No record: Option 2, "When calls fail" below (the provider's call never reached the app); Option 1, the forwarding at the provider.

## When calls fail

| Symptom | Fix |
|---|---|
| Every call gets 403 Forbidden | The provider's outbound IP must match an entry in the IP list, or the credentials must match exactly |
| Every call gets 486 Busy Here | No `sip_auth_type` on the app: set it (step 2) |
| Calls work but no `SIPAuthType` in the answer request | The provider puts a phone number in the Request-URI: it must send to `sip:<app_id>@app.plivo.com` |
| Rejected with 407, then drops | The provider does not answer the digest challenge: set the credentials in its setup |
| Authentication passes but no XML runs | The app needs a working answer URL that returns valid XML (`stream-xml.md`, "Check the XML") |
| Calls work only sometimes | The provider rotates outbound IPs: switch to credentials, or widen the IP list's CIDR range |
| A transfer from a direct SIP call fails with 3030 | `callerId` on `<Dial>`: a Plivo number the user rents |
| 4210 in the record | The provider's call failed the IP or credential check: the first rows above |

Docs: `plivo docs show voice/use-cases/connect-external-numbers`.
