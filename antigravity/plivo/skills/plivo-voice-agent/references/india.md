Read this when the Plivo number is Indian (`country` on the number), before buying, linking, routing or any call, on either path. Rules, card and consent wording are in SKILL.md. Report each item as checked, not known or failed. A failed item blocks linking and calling; buying a number needs only accepted KYC (check 2). Where the agent runs is not asked (check 4). One exception: on a Series mismatch, "Test now on my own phone" allows test calls to the user's own phone only (every other check must still pass).

# India: what a voice agent needs before its first call

## Questions (ask only what is not known)

| Header | When | Question | Options |
|---|---|---|---|
| Purpose | Outgoing calls to anyone but the user (an own-phone test skips it) | What are these calls for? | Service or transaction: "About something the customer already has or just did." · Promotion: "Offers and marketing." · Banking or financial services: "Your company is a bank, lender, insurer or calls for one." |
| Series | The number does not match the purpose | Real <purpose> calls need a <140 or 160>-series number. Those are set up with Plivo outside the CLI and take days to weeks. What now? | Test now on my own phone: "With <landline>. Only your phone is called." · Stop here until I have the number |
| Organisation | Only when the account's currency is not known (check 1). An INR account is the India organisation (SKILL.md pre-check) | Indian numbers need a Plivo organisation in the India data region, and the CLI can't read the region. In the console, is this organisation in the India data region? | Yes, I checked: India · No, or not sure: "I'll show you how to create one." |
| KYC | No application at all, or an `expired` or `draft` one (status step 1); `submitted`, `rejected` and `suspended` follow their next step in check 2 | Indian numbers need your business KYC accepted before they can be rented. How do you want to file it? | From here (recommended): "You give me the documents; I file only when you say go." · In the console: "I'll give you the link." · Not now |
| File KYC | After the `compliance create --dry-run` preview ("KYC from the CLI") | File this KYC application with Plivo now? It's a regulatory filing and can't be undone. | File it · Not yet |

The series follows who is calling (a bank, lender or NBFC, or someone calling for one, needs 160), not the topic of the call.

## The checks

1. **Organisation and data region.** An India data-region organisation; the region is fixed at creation and not readable over the API. An INR account counts as checked (currency, SKILL.md pre-check); otherwise ask the Organisation question. "Yes": checked (you said). "No, or not sure": not known. To get one, recommend the console's organisation switcher: Create New Organization, India data region, same login (`rent-india-numbers`). A separate account with another email also works; offer it only if the user asks. Only India-registered businesses can rent Indian numbers and call on domestic routes. INR accounts can call only within India, whatever the number's country: SKILL.md pre-check and `go-live.md` "Outbound".
2. **KYC.** An Indian number rented on the account passed KYC when it was rented, and its application can have changed since (`suspended`, `expired`): check the current status before linking it or placing any call, the user's own phone included. Not `accepted`, or the number on no accepted row: not done; local work goes on. Next step by status: `submitted`: keep polling; `rejected`: read `rejection_reason`, fix it and `plivo numbers compliance update` ("KYC from the CLI"); `suspended`: unresolved UCC complaints, upload proof on the console UCC dashboard (check 5); `expired`, `draft` or no row: the KYC question above, or Plivo support if the application should still be valid. Look for an `accepted` compliance application (not `submitted`): `plivo numbers compliance list --country IN --status accepted -o json`. To see which numbers each covers: `plivo numbers compliance get <compliance_id> --expand linked_numbers -o json`. A number's `compliance_status` in `numbers get` is not in the published schema: a missing field is not known. `numbers update` on a +91 number is refused unless its attached application is `accepted` and readable, and when none is attached. Never add `--force` to get past it.
3. **Series.** Landline (such as 022, 080) for service and transactional calls; 140-series for promotional calls only; 160-series for banking and financial services only. The wrong series makes every complaint count as UCC, even with consent. 140 and 160 numbers are provisioned offline (DLT registration, a NOC, header and template approval, days to weeks, no CLI): `plivo docs show voice/concepts/140-series-provisioning`, `plivo docs show voice/concepts/160-series-provisioning`. Which series allow `<Stream>` is not documented.
4. **Media anchoring.** Never ask where the agent runs. Say once, where it matters: "For an Indian number, your agent must run in India." Own agent (Audio Streaming): put the line in the feedback list (`streaming.md`). It never blocks buying, linking or a call; a 2070 or 4590 on a call is how a breach shows. Both call legs and the agent stay in India, or the call fails: **2070** (`Violates Media Anchoring`) on Audio Streaming, **4590** (`domestic_anchored_terms_not_met`) on SIP trunks. 4590 is not a KYC check. On SIP the platform must terminate SIP and media in India: LiveKit with region pinning, an ElevenLabs India deployment, or a self-hosted stack in India. **Vapi is not supported**, and no Plivo setting fixes its 4590. OpenAI's SIP or any SIP endpoint outside India: the stop in `sip.md`. Docs: `plivo docs show voice-agents/sip-trunking/deploy/calling-in-india`.
5. **Consent.** Cold calling is prohibited. TRAI counts a pre-recorded or AI-generated voice call as A2P. Service calls (about what the customer already has) and transactional ones (within 30 minutes of their transaction) need no explicit consent; one that supports an ongoing purchase or use needs it, valid 7 days (renewable) or until revoked. A UCC complaint needs opt-in proof within 5 business days: the business logo, the complainant's number, and an opt-in date within 6 months of the complaint. No proof in time blocks the compliance ID for 15 days (valid proof lifts it). 5 or more complaints from different people in any 10 days suspend it for 15 days; a second such violation means TRAI blacklisting, with all telecom resources in India barred for a year. Numbers on a suspended application cannot place calls. Remove complainants at once. Complaints: `plivo api GET /Ucc/`; proof is a multipart upload the CLI cannot send, so upload it on the console UCC dashboard. Rules: `plivo docs show voice/concepts/ucc-management`.
6. **Caller ID.** A Plivo-rented Indian number. An Indian caller ID calls Indian numbers only.

Before any call, the user's own phone included, check the compliance application's current status (check 2). Before the first call to anyone but the user, write down each item with where you saw it: the organisation and region; the legal entity behind the KYC; the caller ID on this account; the compliance application's id and status; the purpose and a matching series; the consent record and a check against complainants and opt-outs; where both legs and the agent run; approved 140 or 160 header and template references where they apply; who owns the rollback and the UCC complaints.

## Dialling Indian landlines

Write a landline destination as `+91` plus the STD code without its leading 0 (`+9180XXXXXXXX`), or as `0` plus the STD code. Never neither, never both. A 10-digit form without the code is read as a mobile number and fails. "Landlines fail, mobiles work" is usually this (`debugging.md`).

## KYC from the CLI

You run the commands; the user supplies the certificate files and the exact legal details (ask in plain text: "Send me the path of each document, and your legal name and CIN, Udyam number or GSTIN exactly as on the certificate."), and answers the File KYC question before anything is filed. Never fill in a value yourself. `create` submits at once: it is a regulatory filing.

```bash
plivo numbers compliance requirements --country IN --number-type local --user-type business -o json   # what to supply, now
plivo numbers compliance create --data @app.json --file 'documents[0].file=@cert.pdf' --dry-run       # then --yes -o json after "File it"
plivo numbers compliance get <compliance_id> --expand documents -o json   # poll: 080/022 review is automated, typically about 5 minutes
plivo numbers buy <number> --dry-run                                       # accepted: attached at purchase for direct brands
plivo numbers compliance link --link +91XXXXXXXXXX=<compliance_id> --dry-run   # numbers you already had
```

- `requirements` is the source of truth: one document, and one `--file`, per returned type. Never hard-code the count. A business PAN alone is not accepted, the same file in two slots is rejected, and the first application must be sealed and signed by an authorised signatory.
- `app.json`: copy the India example under "Create" in `plivo docs show numbers/compliance`. The legal name goes in `end_user.name` and `data_fields.business_name` exactly as on the certificate; the CIN, Udyam number or GSTIN comes from the documents.
- `rejected`: read `rejection_reason`, fix it, run `plivo numbers compliance update` (only on `rejected`; it replaces every document, so re-attach every file).
- `compliance_application_id is required` on `buy` (a reseller, or nothing to attach): `plivo numbers buy <number> --compliance-application-id <compliance_id> --dry-run`, then `--yes`.
- Errors as Plivo returns them: `from parameter is invalid. +91... is not associated with your account` (caller ID not rented here); `Compliance application must be in 'accepted' status. Current status: 'submitted'.` (keep polling); `Compliance application must be in 'rejected' status` (`update` on another status); `Number not found on your account. Only rented numbers can be linked.`; `cannot place calls as its compliance application is not in 'accepted' status`; `... is 'suspended'` (unresolved UCC complaints: upload proof on the console UCC dashboard).

### Resellers and subaccounts

- File one compliance application per end customer, named in `alias`.
- An application filed for a subaccount shows in the console's KYC picker tagged with that subaccount's name, and a number bought with it lands on that subaccount. Over the API the subaccount goes in the application's data and in the purchase, with the compliance application id: follow `plivo docs show numbers/rent-india-numbers` for the exact fields.
- Such a number cannot move to another subaccount or back to the main account. The only way is to release and rebuy, which cannot be undone. Say so before buying for a subaccount.

Docs: `plivo docs show numbers/rent-india-numbers` (documents, statuses and rejection reasons), `plivo docs show voice/concepts/india-calling` (eligibility and calling rules), `plivo docs show voice-agents/sip-trunking/deploy/calling-in-india` (calling in India from a SIP platform).
