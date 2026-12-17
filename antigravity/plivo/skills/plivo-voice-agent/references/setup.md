Read this for status steps 1 and 2 in SKILL.md (no KYC or no number), and for tools, login, credit and the rollback record (stages 1 and 2). Rules, card and consent wording are in SKILL.md.

# Setup: tools, login, credit, number

## Tools

```bash
plivo --version                  # if missing: brew install plivo/tap/plivo, or the install.sh one-liner from the Plivo docs
plivo auth whoami -o json        # exit 2 with AUTH_MISSING: the user logs in (below), then run this again
```

Windows: every command in this skill is bash. Use Git Bash; the venv's programs are in `.venv/Scripts/` (`python`), not `.venv/bin/`; install cloudflared with `winget install --id Cloudflare.cloudflared`. PowerShell and cmd are not covered: say so and ask the user to open Git Bash. WSL is Linux: follow the Linux commands there (`.venv/bin/`, the Linux cloudflared).


Check: `whoami` shows the account the user expects. Read the first name, initial and masked `auth_id` for the card.

## Login

- Login opens a browser, so the user runs it. On their own computer: `plivo login` in a terminal (in Claude Code, `! plivo login`).
- In a container, over SSH or in WSL the browser cannot reach the CLI: the user runs `plivo login` in a terminal on that machine, approves in the browser, then pastes the full URL from the browser's address bar into that terminal. `! plivo login` cannot take that paste.
- Wrong organisation: `plivo auth list`, then `plivo auth use <profile>`. A login for another organisation saves one profile per organisation. A browser login keeps only a 30-day sign-in, no account key (`plivo auth list` shows `credential` `session`); `streaming.md` says where that matters.

If the account is not the one the user meant, ask:

| Header | Question | Options |
|---|---|---|
| Account | You're logged in as <first name> <initial>. (<masked account ID>). Use this account? | Yes · Use another account: "I'll show your other logins, or you can log in again." |

On "Use another account", switch, then run the pre-check again: numbers, KYC and credit belong to the account (SKILL.md change table, row Account).

## Credit

Check: `cash_credits` in `plivo auth whoami -o json` is above 0. If not, read `billing_mode` in `plivo account get -o json`: not `prepaid` (a postpaid account can show 0) is not known: say so and go on. `prepaid`: send the user to <https://cx.plivo.com/home> to add credits, and read `whoami` again when they say it is done. Never quote an amount or a price from memory: <https://www.plivo.com/pricing/> has them. Free steps go on while they recharge: trunks, URIs, credentials, IP lists and apps cost nothing to create.

## The number

### A number the account has

Check: `plivo numbers get <number> -o json` shows it on this account with `voice_enabled` true. Pass numbers to `numbers` commands as digits without `+` (`14155551234`).

Incoming or both: record its `application` now. That is the rollback. Outgoing only: the number only shows as the caller ID and nothing moves, so there is no rollback; say so and skip this table.

| `application` ends with | Rollback |
|---|---|
| `/Application/<app_id>/` | `plivo numbers update <number> --app-id <app_id>` |
| `/Zentrunk/Trunk/<trunk_id>/` | `plivo numbers update <number> --trunk-id <trunk_id>` |
| empty | none: `numbers update` cannot put a number back to no app. Say so before linking or routing it |

Pass only the trailing ID, never the full path. Add the rollback to "Built" on the card.

An Indian number also needs the KYC check in `india.md` before it is linked, routed or used for a call.

### A new number

1. India: rent only after KYC is accepted (`india.md`, "KYC"). If nothing is `accepted`, stop: send the user to <https://cx.plivo.com/phone-numbers?tab=compliance> or file from the CLI (`india.md`). `submitted` is not `accepted`.
2. Search: `plivo numbers search --country <IN or US> --type local --limit 10 -o json` (IN for an INR account, US for USD). Keep numbers with `voice_enabled` true. India: landline numbers (a city code such as 080 or 022); if a number has a `restriction`, show its `restriction_text`. US: only numbers whose `restriction` is null.
3. Ask:

| Header | Question | Options |
|---|---|---|
| Buy number | Pick a number: | Up to three numbers, each "<masked number>: <city> · <setup price> setup + <monthly price> a month" from `setup_rate` and `monthly_rental_rate` |

4. Preview `plivo numbers buy <number> --dry-run`, then ask:

| Header | Question | Options |
|---|---|---|
| Buy | Buy <masked number> for <setup price> now and <monthly price> a month? You can release it anytime. | Buy it · Not now |

   On yes: the same command with `--yes` in place of `--dry-run`. Accounts that keep one compliance application per customer add `--compliance-application-id <id>`.
5. Check: `plivo numbers get <number> -o json` shows it on this account with `voice_enabled` true. Record its `application` as above.

The API gives no currency: add `₹` only when you know the account bills in rupees.

- An empty Indian search although KYC passed: stop and show both outputs.
- `compliance_application_id is required` on `buy`: see `india.md`, "KYC from the CLI".

### A number at another carrier

A number the user cannot port: `external-numbers.md` (forward it to a Plivo number, or have the provider send SIP to the app).

Docs: `plivo docs show numbers/compliance` (KYC and number rules), `plivo docs show numbers/rent-india-numbers` (India).

## Geo permissions (outgoing)

A 403 `Calls to this destination region are barred` on a call, or code 2030, means the account's geo permissions block that country: Voice, Geo Permissions in the console (SIP trunks: Zentrunk, Geo Permissions). Professional accounts can allow only India and the US; other countries need Enterprise. Offer that, or an incoming test instead.

Docs: `plivo docs show voice/concepts/geo-permissions`.
