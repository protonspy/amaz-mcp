#!/usr/bin/env bash
# Installs/upgrades amaz-mcp + the coach-amazfit skill for a native Hermes Agent install.
# Run as root from the directory holding amaz-mcp (linux binary), env.example and coach-amazfit/:
#   sudo bash install-hermes.sh [hermes-user]
# Env: SKIP_CRON=1 skips the Hermes scheduled jobs; TZ_NAME (default America/Sao_Paulo).
set -euo pipefail
HUSER="${1:-hermes}"
HHOME="$(getent passwd "$HUSER" | cut -d: -f6)"
HERMES_HOME="$HHOME/.hermes"
CFG="$HERMES_HOME/config.yaml"
ENVDIR="$HHOME/.config/amaz-mcp"
SRC="$(cd "$(dirname "$0")" && pwd)"
TS="$(date +%Y%m%d-%H%M%S)"
TZ_NAME="${TZ_NAME:-America/Sao_Paulo}"
SKILL=coach-amazfit
as_hermes() { sudo -u "$HUSER" -H bash -lc "$1"; }

[ -f "$CFG" ] || { echo "config not found: $CFG" >&2; exit 1; }

# --- binary -----------------------------------------------------------------
if [ -x /usr/local/bin/amaz-mcp ]; then
  cp -p /usr/local/bin/amaz-mcp "/usr/local/bin/.amaz-mcp.bak-$TS"
fi
install -m 0755 "$SRC/amaz-mcp" /usr/local/bin/amaz-mcp
echo "binary: $(/usr/local/bin/amaz-mcp --version)"

install -d -m 0700 -o "$HUSER" -g "$HUSER" "$ENVDIR"
if [ ! -f "$ENVDIR/env" ]; then
  install -m 0600 -o "$HUSER" -g "$HUSER" "$SRC/env.example" "$ENVDIR/env"
  echo "created $ENVDIR/env (fill in ZEPP_EMAIL / ZEPP_PASSWORD)"
else
  echo "kept existing $ENVDIR/env"
fi

# --- skill ------------------------------------------------------------------
install -d -o "$HUSER" -g "$HUSER" "$HERMES_HOME/skills/saude"
if [ -d "$HERMES_HOME/skills/saude/$SKILL" ]; then
  mkdir -p "$HERMES_HOME/backups"
  tar -C "$HERMES_HOME/skills/saude" -czf "$HERMES_HOME/backups/skill-$SKILL-$TS.tgz" "$SKILL"
fi
rm -rf "$HERMES_HOME/skills/saude/$SKILL"
cp -r "$SRC/$SKILL" "$HERMES_HOME/skills/saude/$SKILL"
chown -R "$HUSER:$HUSER" "$HERMES_HOME/skills/saude"
install -d -m 0700 -o "$HUSER" -g "$HUSER" "$HHOME/saude"
echo "skill: $HERMES_HOME/skills/saude/$SKILL"

# --- diary: data dir + daily backup ---------------------------------------
install -d -m 0700 -o "$HUSER" -g "$HUSER" "$HHOME/.amaz-mcp" "$HHOME/.amaz-mcp/backups"
cat > /etc/cron.d/amaz-fit-backup <<CRON
# Daily copy of the amaz-mcp diary (keeps 14). Installed by install-hermes.sh
CRON_TZ=$TZ_NAME
40 3 * * * $HUSER /usr/local/bin/amaz-mcp --env-file $ENVDIR/env fit-backup $HHOME/.amaz-mcp/backups 14 >/dev/null
CRON
chmod 0644 /etc/cron.d/amaz-fit-backup
echo "backup: /etc/cron.d/amaz-fit-backup -> $HHOME/.amaz-mcp/backups"

# --- MCP server in config.yaml ---------------------------------------------
if grep -qE '^\s+amaz:' "$CFG"; then
  echo "config: mcp server 'amaz' already present"
elif grep -qE '^mcp_servers:' "$CFG"; then
  echo "config: $CFG already has an mcp_servers block; add this under it manually:"
  echo "  amaz: {command: /usr/local/bin/amaz-mcp, args: [--env-file, $ENVDIR/env], timeout: 180}"
else
  mkdir -p "$HERMES_HOME/backups"
  cp -p "$CFG" "$HERMES_HOME/backups/config.yaml.pre-amaz-$TS"
  cat >> "$CFG" <<YAML

mcp_servers:
  amaz:
    command: /usr/local/bin/amaz-mcp
    args: ["--env-file", "$ENVDIR/env"]
    timeout: 180
    connect_timeout: 30
YAML
  chown "$HUSER:$HUSER" "$CFG"
  echo "config: added mcp_servers.amaz (backup in $HERMES_HOME/backups/config.yaml.pre-amaz-$TS)"
fi

# --- restart Hermes so it picks up the new tools ---------------------------
for unit in $(systemctl list-units --all --plain --no-legend 'hermes-gateway*' 'hermes-dashboard*' | awk '{print $1}'); do
  systemctl restart "$unit" && echo "restarted: $unit"
done

# --- scheduled coaching messages (Hermes cron) ------------------------------
if [ "${SKIP_CRON:-0}" != 1 ]; then
  if ! grep -q '^TELEGRAM_HOME_CHANNEL=' "$HERMES_HOME/.env" 2>/dev/null; then
    echo "cron: WARNING no TELEGRAM_HOME_CHANNEL yet: send /sethome in your Telegram chat with the bot so the jobs know where to deliver"
  fi
  existing="$(as_hermes 'hermes cron list 2>/dev/null' || true)"
  add_job() { # name schedule prompt
    if grep -qF "$1" <<<"$existing"; then
      echo "cron: '$1' already exists, kept"
      return
    fi
    as_hermes "hermes cron create $(printf '%q' "$2") $(printf '%q' "$3") --name $(printf '%q' "$1") --skill $SKILL --deliver telegram --timezone $TZ_NAME" \
      && echo "cron: added '$1' ($2)"
  }
  add_job "Coach: bom dia" "0 7 * * *" \
    "Morning coaching message. Follow the 'Morning' section of references/routines.md of the coach-amazfit skill: readiness traffic light from last night's sleep and the watch, today's session from ~/saude/plano.md adjusted to it, pending morning supplements, today's kcal/protein targets. Reply in Brazilian Portuguese, max ~12 lines."
  add_job "Coach: fechamento do dia" "30 21 * * *" \
    "End-of-day coaching message. Follow the 'End of day' section of references/routines.md of the coach-amazfit skill: intake vs targets from fit_day, protein gap and a snack if useful, pending supplements, training logged or not, then one short check-in question. Reply in Brazilian Portuguese, max ~12 lines."
  add_job "Coach: revisao semanal" "0 19 * * 0" \
    "Weekly review. Follow the 'Weekly review' section of references/routines.md of the coach-amazfit skill: fit_report and amaz_period_summary for this week vs last week, training, diet, weight trend, adaptive TDEE, recovery; 3 wins, 1-2 watch-outs, next week's changes; update ~/saude/plano.md and fit_settings targets if needed and say what changed. Reply in Brazilian Portuguese."
fi

echo
echo "Done. Checks:"
echo "  sudo -u $HUSER hermes mcp test amaz      # should list 23 tools"
echo "  sudo -u $HUSER hermes cron list"
