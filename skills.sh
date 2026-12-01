#!/bin/sh
# install the plivo-cli agent skill — one-line installer (no binary required)
#
# Usage:
#   curl -fsSL .../skills.sh | sh                      # the CLI skill (default)
#   curl -fsSL .../skills.sh | sh -s voice-xml         # one named skill
#   curl -fsSL .../skills.sh | sh -s all               # every skill
#
#   (full URL: https://raw.githubusercontent.com/plivo/plivo-cli/main/skills.sh)
#
# Fetches SKILL.md — a single-file reference written for LLM coding agents — and
# drops it where the agent auto-loads it. If you already have the binary,
# `plivo skill install [agents|cli|audio-streaming|sip-trunking|tts|voice-xml|call-forwarding|all]`
# does the same thing offline.
#
# Available skills:
#   agents            build, test and publish Plivo CX agents (AI conversation flows)
#   cli               use the `plivo` CLI instead of raw curl
#   audio-streaming   a voice bot on real calls with <Stream>, from setup to go-live
#   sip-trunking      connect an AI voice platform over SIP trunking
#   tts               turn text into speech with Plivo voices from the CLI
#   voice-xml         write and fix Plivo Voice XML
#   call-forwarding   debug forwarded calls, into Plivo or out of it
#
# This is POSIX sh and works anywhere curl + sh are available (macOS / Linux /
# WSL / Git Bash). Requires the repo to be public.
#
# Env overrides:
#   PLIVO_SKILL_DIR   where to drop SKILL.md
#                     (default: ~/.claude/skills/<skill> — Claude Code.
#                      Point it at another agent's skills directory to install
#                      there instead. Only valid when installing ONE skill.)
set -e

REPO="plivo/plivo-cli"
RAW="https://raw.githubusercontent.com/${REPO}/main"

# ─── Resolve which skill(s) ──────────────────────────────────────────────────
# Each entry is "selector:source-dir:install-dir".
AGENTS_SKILL="agents:skills/plivo-cx-agents:plivo-cx-agents"
CLI_SKILL="cli:skills/plivo-cli:plivo-cli"
STREAM_SKILL="audio-streaming:skills/plivo-audio-streaming:plivo-audio-streaming"
SIP_SKILL="sip-trunking:skills/plivo-sip-trunking:plivo-sip-trunking"
TTS_SKILL="tts:skills/plivo-tts:plivo-tts"
XML_SKILL="voice-xml:skills/plivo-voice-xml:plivo-voice-xml"
CF_SKILL="call-forwarding:skills/plivo-call-forwarding:plivo-call-forwarding"

case "${1:-cli}" in
  agents)          WANTED="$AGENTS_SKILL" ;;
  cli)             WANTED="$CLI_SKILL" ;;
  audio-streaming) WANTED="$STREAM_SKILL" ;;
  sip-trunking)    WANTED="$SIP_SKILL" ;;
  tts)             WANTED="$TTS_SKILL" ;;
  voice-xml)       WANTED="$XML_SKILL" ;;
  call-forwarding) WANTED="$CF_SKILL" ;;
  all)             WANTED="$AGENTS_SKILL $CLI_SKILL $STREAM_SKILL $SIP_SKILL $TTS_SKILL $XML_SKILL $CF_SKILL" ;;
  *)
    echo "✗ Unknown skill: $1" >&2
    echo "  Available: agents, cli, audio-streaming, sip-trunking, tts, voice-xml, call-forwarding, all" >&2
    exit 1
    ;;
esac

# PLIVO_SKILL_DIR names one directory, so it cannot apply to two skills.
if [ -n "${PLIVO_SKILL_DIR:-}" ] && [ "${1:-cli}" = "all" ]; then
  echo "✗ PLIVO_SKILL_DIR installs a single skill; name it instead of \"all\"." >&2
  exit 1
fi

# ─── Download + install each ─────────────────────────────────────────────────
# Stage in a temp file so a failed/partial download never clobbers an existing
# install.
INSTALLED=""
for entry in $WANTED; do
  SELECTOR=$(echo "$entry" | cut -d: -f1)
  SRC_DIR=$(echo "$entry" | cut -d: -f2)
  DEST_NAME=$(echo "$entry" | cut -d: -f3)

  SRC_URL="${RAW}/${SRC_DIR}/SKILL.md"
  SKILL_DIR="${PLIVO_SKILL_DIR:-$HOME/.claude/skills/$DEST_NAME}"
  TARGET="${SKILL_DIR}/SKILL.md"

  echo "→ Downloading ${SELECTOR} skill..."
  TMP=$(mktemp)
  trap 'rm -f "$TMP"' EXIT

  if ! curl -fsSL -o "$TMP" "$SRC_URL"; then
    echo "✗ Download failed: $SRC_URL" >&2
    echo "  Check your connection and that the repo is reachable." >&2
    exit 1
  fi

  # Guard against a 200-with-empty-body or an HTML error page slipping through.
  if [ ! -s "$TMP" ]; then
    echo "✗ Downloaded skill is empty: $SRC_URL" >&2
    exit 1
  fi

  echo "→ Installing to ${TARGET}..."
  mkdir -p "$SKILL_DIR"
  mv "$TMP" "$TARGET"
  trap - EXIT
  INSTALLED="${INSTALLED}  ${TARGET}
"
done

# plivo-first-agent (v1.1.3) is now part of plivo-audio-streaming. Remove the
# old copy so an agent never sees both.
OLD_FIRST_AGENT="$HOME/.claude/skills/plivo-first-agent"
case " $WANTED " in
  *" $STREAM_SKILL "*)
    if [ -z "${PLIVO_SKILL_DIR:-}" ]; then
      if [ -L "$OLD_FIRST_AGENT" ]; then
        rm -f "$OLD_FIRST_AGENT"
        echo "→ Removed retired skill: $OLD_FIRST_AGENT (now part of plivo-audio-streaming)"
      elif [ -d "$OLD_FIRST_AGENT" ]; then
        # v1.1.3 wrote only SKILL.md; anything else in the folder is the user's.
        rm -f "$OLD_FIRST_AGENT/SKILL.md"
        if rmdir "$OLD_FIRST_AGENT" 2>/dev/null; then
          echo "→ Removed retired skill: $OLD_FIRST_AGENT (now part of plivo-audio-streaming)"
        else
          echo "→ Removed $OLD_FIRST_AGENT/SKILL.md; kept the folder, which holds other files"
        fi
      fi
    fi
    ;;
esac

echo
echo "✓ Installed:"
printf '%s' "$INSTALLED"
echo
echo "Agents that read ~/.claude/skills (e.g. Claude Code) will auto-load them."
echo "Other agents: point PLIVO_SKILL_DIR at their skills directory and re-run."
