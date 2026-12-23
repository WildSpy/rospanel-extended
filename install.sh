#!/usr/bin/env bash
#
# RosPanel quick installer.
#
#   curl -Ls https://raw.githubusercontent.com/WildSpy/rospanel-extended/main/install.sh | sudo bash
#
# Downloads the latest release binary, installs it as a systemd service via
# `rospanel install`, and prints the one-time first-run credentials. Xray,
# geo-bases and the TLS certificate are fetched by the panel itself on first run.
#
# Node mode: pass --join '<url>' (from the panel's Add-node dialog) to install this
# server as a panel-managed VPN node instead of a standalone panel:
#
#   curl -Ls .../install.sh | sudo bash -s -- --join 'https://panel/…/v1/join#<token>'
#
# Node update: pass --update-node on an installed node to swap its agent for this
# repository's build (checksum-verified), keeping the node joined. This is how a
# node installed from another repository (e.g. upstream AppsGanin/rospanel) moves
# over: its agent self-updates only from its own repository, never from the panel.
#
#   curl -Ls .../install.sh | sudo bash -s -- --update-node
#
# Optional environment variables (all honoured by `rospanel install`):
#   ROSPANEL_HOST=vpn.example.com     bind a domain (enables ACME TLS)
#   ROSPANEL_ACME_EMAIL=you@mail.com  contact e-mail for Let's Encrypt
#   ROSPANEL_VERSION=v1.2.3           install a specific release (default: latest)
#
set -euo pipefail

REPO="WildSpy/rospanel-extended"
IMAGE="ghcr.io/wildspy/rospanel-extended"   # GHCR image name is always lowercase
VERSION="${ROSPANEL_VERSION:-latest}"
ASSET=""   # resolved from the host architecture in the preflight checks below

# --- parse args: --join <url> [--insecure] switches to node mode --------------
JOIN_URL=""
JOIN_INSECURE=""
UFW_FLAG=""
CANDIDATE_ADDR=""
MASTER_URL=""
PAIR_TOKEN=""
NODE_UPDATE=""
while [ $# -gt 0 ]; do
	case "$1" in
		--update-node) NODE_UPDATE=1; shift ;;
		--join)
			[ $# -ge 2 ] || die "--join requires a URL (from the panel's Add-node dialog)"
			JOIN_URL="$2"; shift 2 ;;
		--join=*)    JOIN_URL="${1#--join=}"; shift ;;
		--setup-ufw) UFW_FLAG="--setup-ufw"; shift ;;
		--insecure)  JOIN_INSECURE="--insecure"; shift ;;
		--candidate)
			[ $# -ge 2 ] || die "--candidate requires an address (e.g. 1.2.3.4:8080)"
			CANDIDATE_ADDR="$2"; shift 2 ;;
		--candidate=*) CANDIDATE_ADDR="${1#--candidate=}"; shift ;;
		--master)
			[ $# -ge 2 ] || die "--master requires a master panel URL"
			MASTER_URL="$2"; shift 2 ;;
		--master=*) MASTER_URL="${1#--master=}"; shift ;;
		--pair-token)
			[ $# -ge 2 ] || die "--pair-token requires a pairing token"
			PAIR_TOKEN="$2"; shift 2 ;;
		--pair-token=*) PAIR_TOKEN="${1#--pair-token=}"; shift ;;
		*)           shift ;;
	esac
done

# --- pretty output ----------------------------------------------------------
if [ -t 1 ]; then
	RED=$'\033[31m'; GRN=$'\033[32m'; YEL=$'\033[33m'; BLD=$'\033[1m'; RST=$'\033[0m'
else
	RED=''; GRN=''; YEL=''; BLD=''; RST=''
fi
info() { printf '%s==>%s %s\n' "$GRN" "$RST" "$*"; }
warn() { printf '%s==>%s %s\n' "$YEL" "$RST" "$*" >&2; }
die()  { printf '%serror:%s %s\n' "$RED" "$RST" "$*" >&2; exit 1; }

# --- preflight checks -------------------------------------------------------
[ "$(id -u)" -eq 0 ] || die "run as root (use: sudo bash <(curl -Ls ...))"
[ "$(uname -s)" = "Linux" ] || die "RosPanel runs on Linux + systemd only"
command -v systemctl >/dev/null 2>&1 || die "systemctl not found — systemd is required"

# Map the host arch to the release asset (must match the GOARCH names the
# release workflow builds: rospanel-linux-amd64 / rospanel-linux-arm64).
arch="$(uname -m)"
case "$arch" in
	x86_64|amd64)   ASSET="rospanel-linux-amd64" ;;
	aarch64|arm64)  ASSET="rospanel-linux-arm64" ;;
	*) die "unsupported architecture: ${arch}" ;;
esac

if command -v curl >/dev/null 2>&1; then
	fetch() { curl -fsSL -o "$1" "$2"; }
elif command -v wget >/dev/null 2>&1; then
	fetch() { wget -qO "$1" "$2"; }
else
	die "neither curl nor wget found — install one and retry"
fi

# --- ask for a domain (skipped if ROSPANEL_HOST is preset or no terminal) ---
# The recommended install is piped (curl … | sudo bash), so the script body
# already occupies stdin — read the prompts from the controlling terminal
# (/dev/tty) instead. Opening fd 3 on /dev/tty fails when there is no terminal
# (cron, CI, non-interactive SSH); in that case we skip and serve over IP.
# Node mode needs no domain prompt (the panel assigns the node its host).
if [ -z "$JOIN_URL" ] && [ -z "$CANDIDATE_ADDR" ] && [ -z "$NODE_UPDATE" ] && [ -z "${ROSPANEL_HOST:-}" ] && { exec 3</dev/tty; } 2>/dev/null; then
	printf '%sDomain for the panel%s (leave empty to serve over IP): ' "$BLD" "$RST" >&2
	read -r answer <&3 || answer=""
	ROSPANEL_HOST="$(printf '%s' "$answer" | tr -d '[:space:]')"
	if [ -n "$ROSPANEL_HOST" ] && [ -z "${ROSPANEL_ACME_EMAIL:-}" ]; then
		printf '%sACME e-mail%s for Let'\''s Encrypt (optional): ' "$BLD" "$RST" >&2
		read -r email <&3 || email=""
		ROSPANEL_ACME_EMAIL="$(printf '%s' "$email" | tr -d '[:space:]')"
	fi
	exec 3<&-
fi
ROSPANEL_REPO="${ROSPANEL_REPO:-$REPO}"
export ROSPANEL_HOST ROSPANEL_ACME_EMAIL ROSPANEL_REPO

# --- resolve download URL ---------------------------------------------------
if [ "$VERSION" = "latest" ]; then
	url="https://github.com/${REPO}/releases/latest/download/${ASSET}"
else
	url="https://github.com/${REPO}/releases/download/${VERSION}/${ASSET}"
fi

# --- download ---------------------------------------------------------------
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
info "downloading ${BLD}${ASSET}${RST} (${VERSION})"
fetch "$tmp/rospanel" "$url" || die "download failed: $url"
[ -s "$tmp/rospanel" ] || die "downloaded file is empty — check the version tag"
chmod +x "$tmp/rospanel"

# --- node update: swap an installed node's agent for this repository's build ----
# The node's identity and config live in /var/lib/rospanel-node and are left alone,
# so it stays joined to its panel. Verified against the release's SHA256SUMS before
# anything is replaced; a mismatch (or a release published between the two
# downloads) stops here with the old agent untouched.
if [ -n "$NODE_UPDATE" ]; then
	unit=/etc/systemd/system/rospanel-node.service
	bin=/usr/local/bin/rospanel
	[ -f "$unit" ] || die "no rospanel-node service on this server — --update-node updates an installed node (to add one, use --join)"
	# The panel and a node on one server share the binary: the panel is updated from
	# the panel, not swapped from under it.
	systemctl is-active --quiet rospanel && die "the panel itself runs on this server (rospanel.service) — update the panel instead"
	command -v sha256sum >/dev/null 2>&1 || die "sha256sum not found"
	sums_url="${url%/*}/SHA256SUMS"
	fetch "$tmp/SHA256SUMS" "$sums_url" || die "download failed: $sums_url"
	want="$(awk -v a="$ASSET" '$2 == a || $2 == "*" a { print $1 }' "$tmp/SHA256SUMS")"
	[ -n "$want" ] || die "SHA256SUMS has no entry for ${ASSET}"
	got="$(sha256sum "$tmp/rospanel" | awk '{ print $1 }')"
	[ "$got" = "$want" ] || die "checksum mismatch for ${ASSET} — nothing was changed"
	old="$("$bin" version 2>/dev/null || echo unknown)"
	# The agent being replaced stays next to the new one, so going back is one move.
	[ -f "$bin" ] && cp -f "$bin" "$bin.prev"
	install -m 0755 "$tmp/rospanel" "$bin.new"
	mv -f "$bin.new" "$bin"
	info "restarting rospanel-node"
	systemctl restart rospanel-node
	info "${GRN}done${RST} — ${old} → $("$bin" version 2>/dev/null)"
	info "the node reconnects to the panel on its own; logs: ${BLD}journalctl -u rospanel-node -f${RST}"
	info "to go back: ${BLD}mv -f ${bin}.prev ${bin} && systemctl restart rospanel-node${RST}"
	exit 0
fi

# --- node mode: join the panel and install the node service, then stop --------
if [ -n "$JOIN_URL" ]; then
	info "installing as a ${BLD}panel-managed node${RST}"
	"$tmp/rospanel" node install --join "$JOIN_URL" $JOIN_INSECURE $UFW_FLAG \
		|| die "node install failed"
	echo
	info "${GRN}done${RST} — the node will appear online in the panel shortly"
	info "logs: ${BLD}journalctl -u rospanel-node -f${RST}"
	exit 0
fi

# --- candidate mode: run as master migration candidate in passive mode -------
if [ -n "$CANDIDATE_ADDR" ]; then
	info "installing as a ${BLD}master migration candidate${RST}"
	"$tmp/rospanel" candidate-install --addr "$CANDIDATE_ADDR" --master "$MASTER_URL" --pair-token "$PAIR_TOKEN"
	info "candidate HTTPS service: ${BLD}systemctl status rospanel${RST}"
	exit 0
fi

# --- install (copies binary → /usr/local/bin, writes unit, enables+starts) --
info "installing systemd service"
[ -n "${ROSPANEL_HOST:-}" ] && info "domain: ${BLD}${ROSPANEL_HOST}${RST} (ACME TLS will be requested)"
# Capture a journal cursor just before install so we read only NEW log lines.
# A cursor is monotonic by write order, so it is robust against clock skew —
# a wall-clock --since can wrongly exclude the FIRST-RUN line on hosts whose
# clock steps during boot. An empty cursor (no prior rospanel journal entries)
# safely falls back to an unscoped read.
log_cursor="$(journalctl -u rospanel --no-pager -n 0 --show-cursor 2>/dev/null | sed -n 's/^-- cursor: //p')"
"$tmp/rospanel" install $UFW_FLAG

# --- first-run credentials --------------------------------------------------
# A fresh boot initialises the DB before it logs the FIRST-RUN block, which can
# take ~10-30s — so poll for up to ~40s instead of giving up after a few
# seconds, and wait for the whole block (the Password line) so a half-written
# journal entry is never printed.
info "fetching first-run credentials"
journal_args=(-u rospanel --no-pager)
if [ -n "$log_cursor" ]; then
	journal_args+=(--after-cursor="$log_cursor")
fi
creds=""
ready=""
for ((i = 0; i < 40; i++)); do
	# The normal ready line also mentions FIRST-RUN CREDENTIALS. Only
	# accept a complete banner from this invocation, never its reminder.
	logs="$(journalctl "${journal_args[@]}" 2>/dev/null || true)"
	banner="$(printf '%s\n' "$logs" | grep -F -A6 'FIRST-RUN CREDENTIALS (shown' || true)"
	case "$banner" in *"Full URL"*Password*) creds="$banner"; break ;; esac
	case "$logs" in *"startup: ready"*) ready=1; break ;; esac
	sleep 1
done

echo
if [ -n "$creds" ]; then
	printf '%s\n' "$creds"
	echo
	info "${GRN}done${RST} — open the ${BLD}Full URL${RST} above and log in"
elif [ -n "$ready" ]; then
	info "${GRN}done${RST} — panel is ready. Use the existing panel URL and credentials."
else
	# No FIRST-RUN block after ~40s usually means the service didn't reach the
	# "initializing panel" stage — it's still downloading Xray, stuck on ACME, or
	# crash-looping. Surface the state + recent log right here so the reason is
	# obvious instead of leaving the operator with an empty grep.
	warn "first-run credentials not captured within ~40s"
	state="$(systemctl is-active rospanel 2>/dev/null || true)"
	info "service state: ${BLD}${state:-unknown}${RST}"
	info "recent log (the last '${BLD}startup:${RST}' line shows where it stopped):"
	journalctl -u rospanel --no-pager -n 15 2>/dev/null | sed 's/^/    /'
	echo
	info "re-check creds:  ${BLD}journalctl -u rospanel | grep -F -A6 'FIRST-RUN CREDENTIALS (shown'${RST}"
	info "full log:        ${BLD}journalctl -xeu rospanel${RST}"
	info "service status:  ${BLD}systemctl status rospanel${RST}"
fi
echo
info "manage: ${BLD}rospanel status|restart|stop|uninstall${RST}"
