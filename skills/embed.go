// Package skills embeds the Plivo skill files so `plivo skill install` can
// write them out without a network round-trip.
//
// The SKILL.md files in this directory are the source of truth. `make
// plugin-skills` copies them into plugin/skills (the Cursor, Codex and other
// plugin marketplaces) and antigravity/plivo/skills (Google Antigravity), which
// those tools read from fixed paths. Edit them here, never in the copies.
package skills

import _ "embed"

// CXAgents builds, tests and publishes Plivo CX agents.
//
//go:embed plivo-cx-agents/SKILL.md
var CXAgents string

// CLI is the reference for the plivo command line, the default skill.
//
//go:embed plivo-cli/SKILL.md
var CLI string

// AudioStreaming puts a voice bot on real calls with the Stream element.
//
//go:embed plivo-audio-streaming/SKILL.md
var AudioStreaming string

// SIPTrunking connects an AI voice platform over SIP trunking.
//
//go:embed plivo-sip-trunking/SKILL.md
var SIPTrunking string

// TTS turns text into speech with Plivo voices.
//
//go:embed plivo-tts/SKILL.md
var TTS string

// VoiceXML writes and fixes Plivo Voice XML.
//
//go:embed plivo-voice-xml/SKILL.md
var VoiceXML string

// CallForwarding debugs forwarded calls, into Plivo or out of it.
//
//go:embed plivo-call-forwarding/SKILL.md
var CallForwarding string
