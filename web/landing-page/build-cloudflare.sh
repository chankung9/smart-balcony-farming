#!/bin/sh
# Static-only publish directory; no dependency installation or server.
set -eu
cd "$(dirname "$0")"
id=""
if [ "${CF_PAGES_BRANCH:-}" = "main" ]; then
  id="${FORMSPREE_FORM_ID:-}"
fi
case "$id" in
  *[!a-zA-Z0-9]*) echo "Invalid FORMSPREE_FORM_ID: provide only the public form ID" >&2; exit 1 ;;
esac
if [ "${#id}" -gt 64 ]; then
  echo "Invalid FORMSPREE_FORM_ID length" >&2
  exit 1
fi
rm -rf dist
mkdir dist
cp index.html dist/
cp -R assets dist/
printf 'window.SMART_FARM_FORM_ID = "%s";\n' "$id" > dist/assets/js/form-config.js
if [ -n "$id" ]; then
  echo "Static landing page staged with live form configuration"
else
  echo "Static landing page staged with review-only form"
fi
