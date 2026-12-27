#!/usr/bin/env bash
# Builds the live preview of HomeTranslate itself: the real site, on the example
# data in example/ instead of a server. projects/homebox/build.sh explains the
# HT_ variables.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$HT_WORK/web" "$(dirname "$HT_OUT")"
find "$HT_WORK/web" -mindepth 1 -maxdepth 1 ! -name node_modules -exec rm -rf {} +
tar -C "$HT_SRC/web" --exclude=./node_modules --exclude=./dist -cf - . | tar -C "$HT_WORK/web" -xf -
cp "$here/example/"*.ts "$HT_WORK/web/src/"
cp "$HT_TOOLS/bridge/bridge.js" "$HT_WORK/web/src/ht-bridge.js"
cp "$HT_TOOLS/bridge/bridge.d.ts" "$HT_WORK/web/src/ht-bridge.d.ts"

cd "$HT_WORK/web"
export CI=1
pnpm install --frozen-lockfile --prefer-offline
next="$HT_OUT.next"
rm -rf "$next"
pnpm exec vite build --mode demo --base ./ --outDir "$next" --emptyOutDir

mkdir -p "$next/__ht"
cp "$HT_TOOLS/bridge/frame.js" "$next/__ht/frame.js"
sed -i 's|<head>|<head><script src="__ht/frame.js"></script>|' "$next/index.html"
node "$HT_TOOLS/preview/index.mjs" "$next" "$here/scenes.json"

rm -rf "$HT_OUT.old"
[ -e "$HT_OUT" ] && mv "$HT_OUT" "$HT_OUT.old"
mv "$next" "$HT_OUT"
rm -rf "$HT_OUT.old"
