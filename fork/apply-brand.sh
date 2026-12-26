#!/usr/bin/env bash
# Rebrand the checkout as Kłos (fork/brand.env) before an image build.
# It edits the working tree only; never commit the result. Every edit checks
# that it matched, so an upstream change it no longer fits fails the build
# loudly instead of shipping a half-branded server.
#
# Identifiers stay Silo's (plugin IDs, API paths, X-Silo-* headers, settings
# keys, database names), so a Kłos server keeps Silo's data, clients and
# plugins working and upstream merges stay clean.
#
#   fork/apply-brand.sh            # from the repository root
set -euo pipefail
cd "$(dirname "$0")/.."
# shellcheck disable=SC1091
. fork/brand.env
export APP_NAME THEME_COLOR KLOS_OWNER PUSH_RELAY_URL APNS_TOPIC

if [ -f fork/.applied ]; then
  echo "brand already applied"
  exit 0
fi

# edit <file> <perl substitution using $ENV{...}>: fails when nothing changed.
edit() {
  local file=$1 code=$2
  perl -0pi -e "BEGIN { \$n = 0 } \$n += ($code); END { exit(\$n ? 0 : 3) }" "$file" \
    || { echo "apply-brand: '$code' matched nothing in $file" >&2; exit 1; }
}

# Web app: every user-facing bare "Silo" names the product. Hyphenated forms
# are protocol or repository names (X-Silo-Device-Id, Silo-Server) and
# identifiers such as SiloBrand do not match; generated API files are skipped.
mapfile -t web_files < <(grep -rlw --include='*.ts' --include='*.tsx' 'Silo' web/src \
  | grep -v -e '\.test\.' -e '^web/src/api/v2/schema\.ts$' -e '^web/src/api/v2/operations\.ts$')
[ "${#web_files[@]}" -gt 0 ] || { echo "apply-brand: no web strings found" >&2; exit 1; }
perl -pi -e 's/(?<![-\w])Silo(?![-\w])/$ENV{APP_NAME}/g' "${web_files[@]}"
mapfile -t locale_files < <(ls web/src/locales/*.json)
[ "${#locale_files[@]}" -gt 0 ] || { echo "apply-brand: no locale catalogs found" >&2; exit 1; }
perl -pi -e 's/(?<![-\w])Silo(?![-\w])/$ENV{APP_NAME}/g' "${locale_files[@]}"
edit web/index.html 's{<title>Silo</title>}{<title>$ENV{APP_NAME}</title>}'
edit web/public/site.webmanifest 's/"(name|short_name)": "Silo"/"$1": "$ENV{APP_NAME}"/g'
edit web/public/site.webmanifest 's/"(theme_color|background_color)": "#[0-9a-fA-F]{6}"/"$1": "$ENV{THEME_COLOR}"/g'

# Server defaults: the name a fresh server shows, Jellyfin clients see and
# emails come from. A name an administrator saved is kept.
edit internal/config/admin_settings.go 's/("(?:branding\.server_name|jellyfin_compat\.server_name|email\.from_name)":\s*)"Silo"/$1"$ENV{APP_NAME}"/g'
edit internal/config/db_loader.go 's/("jellyfin_compat\.server_name", )"Silo"/$1"$ENV{APP_NAME}"/'
edit internal/mail/mail.go 's/(cfg\.fromName = )"Silo"/$1"$ENV{APP_NAME}"/'
edit internal/invitations/email.go 's/(product = )"Silo"/$1"$ENV{APP_NAME}"/'
edit internal/passwordreset/email.go 's/(product = )"Silo"/$1"$ENV{APP_NAME}"/'
edit internal/signinlinks/email.go 's/(product = )"Silo"/$1"$ENV{APP_NAME}"/'
edit internal/branding/branding.go 's/(DefaultServerName\s*= )"Silo"/$1"$ENV{APP_NAME}"/'
edit internal/notifications/server_channel_payload.go 's/(siloSenderName = )"Silo"/$1"$ENV{APP_NAME}"/'

# Plugins: the built-in catalogs are the Kłos copies, and first-party plugin
# IDs (still silo.*) install only from the Kłos copy of their repository,
# built by Silo's shared release workflow (the signer stays Silo's).
edit internal/plugins/catalog_channels.go 's{https://raw\.githubusercontent\.com/Silo-Server/silo-plugins/main/manifest\.json}{https://raw.githubusercontent.com/$ENV{KLOS_OWNER}/klos-plugins/main/manifest.json}'
edit internal/plugins/catalog_channels.go 's{https://raw\.githubusercontent\.com/Silo-Community/silo-plugins/main/manifest\.json}{https://raw.githubusercontent.com/$ENV{KLOS_OWNER}/klos-community/main/manifest.json}'
edit internal/plugins/catalog_channels.go 's/(DefaultRepositoryName = )"Silo maintained"/$1"$ENV{APP_NAME} maintained"/'
edit internal/plugins/catalog_channels.go 's/(ApprovedCommunityRepositoryName = )"Approved community"/$1"$ENV{APP_NAME} community"/'
edit internal/plugins/catalog_channels.go 's{"https://github\.com/Silo-Server/silo-plugin-([a-z0-9-]+)"}{"https://github.com/$ENV{KLOS_OWNER}/klos-plugin-$1"}g'

# Push: only once the Kłos relay runs. The server then accepts Apple devices
# of the Kłos apps' topic as well as Silo's.
if [ -n "$PUSH_RELAY_URL" ]; then
  edit internal/notifications/settings.go 's{(DefaultPushRelayURL = )"https://[^"]+"}{$1"$ENV{PUSH_RELAY_URL}"}'
fi
if [ -n "$APNS_TOPIC" ]; then
  edit internal/notifications/push_devices.go 's/if topic != ApplePushTopicSilo \{/if topic != ApplePushTopicSilo && topic != "$ENV{APNS_TOPIC}" {/'
fi

# Icons, favicon, mark and wordmarks.
cp -R fork/overlay/. .

touch fork/.applied
echo "applied brand $APP_NAME"
