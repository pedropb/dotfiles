#!/bin/sh
# Invoke from a per-user macOS LaunchAgent. This never creates an A record.
set +x
set -eu
umask 077
[ "$(/usr/bin/uname -s)" = Darwin ] || { echo 'macOS is required' >&2; exit 1; }

config=$HOME/.config/ultimate/gateway.json
state=$HOME/.local/state/ultimate-acme
domain=$(jq -er '.domain | strings | select(length <= 251 and test("\\A([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\\z"))' "$config")
label=$(jq -er '.keychainLabel | strings | select(length > 0 and (test("[[:cntrl:]]") | not))' "$config")
/bin/mkdir -p "$state"
/bin/chmod 700 "$state"

set -- --path "$state" --accept-tos --dns cloudflare --domains "$domain" --domains "*.$domain"
if [ -s "$state/certificates/$domain.crt" ] && [ -s "$state/certificates/$domain.key" ]; then
    set -- "$@" renew --force-cert-domains --dynamic
else
    set -- "$@" run
fi

# Start clean: an interactive caller's Cloudflare endpoint, credentials or
# debug settings must not redirect or log the Keychain credential. Only the
# label crosses exec in argv; lego receives the password in its environment.
exec /usr/bin/env -i HOME="$HOME" PATH="$PATH" /bin/sh -c '
    set -eu
    label=$1; shift
    CLOUDFLARE_DNS_API_TOKEN=$(/usr/bin/security find-generic-password -l "$label" -w) || {
        echo "Cannot read the Cloudflare token from Keychain" >&2; exit 1;
    }
    case $CLOUDFLARE_DNS_API_TOKEN in
        ""|*[!a-zA-Z0-9._~+/=-]*) echo "Invalid Cloudflare token in Keychain" >&2; exit 1 ;;
    esac
    export CLOUDFLARE_DNS_API_TOKEN
    exec lego "$@"
' certificates "$label" "$@"
