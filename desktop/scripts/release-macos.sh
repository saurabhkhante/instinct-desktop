#!/usr/bin/env bash
# Build a universal (Apple silicon + Intel) macOS release: app bundle + DMG.
#
# Unsigned (local use):   scripts/release-macos.sh
# Signed + notarized:     SIGN_IDENTITY="Developer ID Application: Your Name (TEAMID)" \
#                         NOTARY_PROFILE=instinct-notary scripts/release-macos.sh
#
# NOTARY_PROFILE is a notarytool keychain profile, created once with:
#   xcrun notarytool store-credentials instinct-notary --apple-id you@example.com --team-id TEAMID
set -euo pipefail
cd "$(dirname "$0")/.."

WAILS="${WAILS:-$(command -v wails || echo "$HOME/go/bin/wails")}"
VERSION="${VERSION:-$(python3 -c 'import json;print(json.load(open("wails.json"))["info"]["productVersion"])')}"
APP="build/bin/Instinct Desktop.app"
DMG="build/bin/Instinct-Desktop-${VERSION}-macos.dmg"

echo "==> Frontend (the Go binary embeds frontend/dist)"
(cd frontend && npm ci --no-audit --no-fund && npm run build)

echo "==> Tests"
go test -count=1 ./...

echo "==> Building ${VERSION} (universal)"
# Go 1.27 targets macOS 13+; keep cgo objects on the same minimum.
export CGO_CFLAGS="-mmacosx-version-min=13.0" CGO_LDFLAGS="-mmacosx-version-min=13.0" MACOSX_DEPLOYMENT_TARGET=13.0
"$WAILS" build -clean -platform darwin/universal -trimpath -ldflags "-s -w -X main.Version=${VERSION}"

if [[ -n "${SIGN_IDENTITY:-}" ]]; then
  echo "==> Signing with: ${SIGN_IDENTITY}"
  codesign --force --deep --options runtime --timestamp --sign "$SIGN_IDENTITY" "$APP"
  codesign --verify --strict --verbose=2 "$APP"
else
  echo "==> No SIGN_IDENTITY: ad-hoc signed. Other Macs will block it until it is signed and notarized."
fi

echo "==> Packaging ${DMG}"
STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT
cp -R "$APP" "$STAGE/"
ln -s /Applications "$STAGE/Applications"
rm -f "$DMG"
hdiutil create -volname "Instinct Desktop" -srcfolder "$STAGE" -ov -format UDZO "$DMG" >/dev/null

if [[ -n "${SIGN_IDENTITY:-}" ]]; then
  codesign --force --timestamp --sign "$SIGN_IDENTITY" "$DMG"
  if [[ -n "${NOTARY_PROFILE:-}" ]]; then
    echo "==> Notarizing (this takes a few minutes)"
    xcrun notarytool submit "$DMG" --keychain-profile "$NOTARY_PROFILE" --wait
    xcrun stapler staple "$DMG"
    spctl --assess --type open --context context:primary-signature --verbose "$DMG"
  else
    echo "==> No NOTARY_PROFILE: signed but not notarized."
  fi
fi

shasum -a 256 "$DMG"
echo "Done: $DMG"
