#!/bin/bash
# Build the tie-gui apps as Android APKs using `fyne package`.
#
# imgview and tie-view get the full, libmpv-backed build: in-app video playback
# and real video thumbnails work on Android, matching desktop. They link against
# a libmpv (plus ffmpeg) cross-compiled for arm64-v8a and vendored under
# third_party/android-libs/ (see docs/ANDROID.md for how those were produced).
# After `fyne package` links the app, bundle-native-libs.sh injects the native
# .so files into the APK's lib/arm64-v8a/ and re-signs it.
#
# tie-audio plays on-device through OpenSL ES (an Android system library,
# linked from the NDK sysroot) or drives a pwplay-server over HTTP; either
# way it bundles no native libraries. It does import the gallery (album grid),
# which pulls in mpvplayer, so it is always built with `-tags nompv`: the stub
# compiles without mpv headers and leaves the APK with no libmpv dependency
# to bundle. (Without the tag, a solo `build-android.sh tie-audio` fails on
# `mpv/client.h`, and a combined build silently links libmpv it never ships.)
#
# tie-audio ships its own cmd/tie-audio/AndroidManifest.xml (the generated
# template cannot declare the media playback foreground service); keep it in
# sync with the fork's template when bumping fyne. The service lives in the
# fork's dex (internal/driver/mobile/app/PlaybackService.java) — after
# editing it, regenerate dex.go as described below.
#
# For a libmpv-free build of the viewers (no video, no native libs to bundle),
# pass NOMPV=1 — it adds `-tags nompv` and skips the bundling step.
#
# Requirements:
#   - Android SDK + NDK, with ANDROID_HOME / ANDROID_NDK_HOME set (or the
#     defaults below adjusted to your machine)
#   - the fyne fork submodule checked out: git submodule update --init
#     (the `fyne` packaging tool is built from the fork, see below)
#   - vendored native libs in third_party/android-libs/ (viewers only, unless NOMPV=1)
#
# The packaging tool MUST be the fork's cmd/fyne, not the upstream
# fyne.io/tools CLI: `fyne package` embeds a precompiled classes.dex of
# GoNativeActivity.java (cmd/fyne/internal/mobile/dex.go), and the fork's
# Java adds `setSystemBarsVisible` (SetFullScreen → immersive mode). An APK
# packaged with the upstream tool silently lacks that method, so hiding the
# system bars becomes a no-op. This script builds the fork's tool into
# .build/fyne and uses it; FYNE_CMD=/path/to/fyne overrides that.
# After editing GoNativeActivity.java, regenerate dex.go:
#   cd third_party/fyne/cmd/fyne/internal/mobile && go generate  (needs javac,
#   ANDROID_HOME with an API 30+ platform and build-tools ≥ 34 for d8)
#
# Usage:
#   ./build-android.sh                    # build all APKs, arm64, with libmpv
#   ./build-android.sh imgview            # build just one app
#   ./build-android.sh tie-audio   # (no libmpv involved either way)
#   NOMPV=1 ./build-android.sh            # libmpv-free viewer build (no video)
#   RELEASE=1 ./build-android.sh          # release build (signed)

set -euo pipefail

cd "$(dirname "$0")"
ROOT="$PWD"

TARGET="${TARGET:-android/arm64}"
NOMPV="${NOMPV:-0}"

# app_id for each buildable command.
app_id() {
    case "$1" in
        imgview) echo "github.com.uidbz.imgview" ;;
        tie-view) echo "github.com.uidbz.tieview" ;;
        tie-audio) echo "github.com.uidbz.tieaudio" ;;
        *) echo "error: unknown app '$1' (expected imgview, tie-view or tie-audio)" >&2; exit 1 ;;
    esac
}

# needs_mpv: the viewers link libmpv and need the vendored native libs;
# tie-audio is a remote client and bundles none.
needs_mpv() {
    case "$1" in
        imgview|tie-view) return 0 ;;
        *) return 1 ;;
    esac
}

# Decide which apps to build.
if [ "$#" -ge 1 ]; then
    APPS=("$@")
else
    APPS=(imgview tie-view tie-audio)
fi

# Does any requested app link libmpv?
mpv_required=0
for app in "${APPS[@]}"; do
    if needs_mpv "$app"; then
        mpv_required=1
    fi
done

# Discover the Android SDK/NDK generically (see android-env.sh). Override by
# exporting ANDROID_HOME / ANDROID_NDK_HOME before running this script.
source "$ROOT/android-env.sh"

if [ -z "${ANDROID_HOME:-}" ]; then
    echo "error: Android SDK not found. Set ANDROID_HOME to your SDK root." >&2
    exit 1
fi
if [ -z "${ANDROID_NDK_HOME:-}" ]; then
    echo "error: Android NDK not found. Set ANDROID_NDK_HOME to your NDK root." >&2
    exit 1
fi
export PATH="$ANDROID_HOME/platform-tools:$PATH"
echo "Using Android SDK: $ANDROID_HOME"
echo "Using Android NDK: $ANDROID_NDK_HOME"

# Vendored native libs + headers for the libmpv-backed build.
VENDOR="$ROOT/third_party/android-libs"
ABI_DIR="$VENDOR/arm64-v8a"

# The libmpv fork lives in a submodule; without it the replace directive in
# go.mod points at an empty directory and the build fails.
if [ ! -f third_party/fyne/go.mod ]; then
    echo "fyne submodule missing; initializing..." >&2
    git submodule update --init --recursive
fi

# Build the packaging tool from the fork (see header). Rebuilt on every run;
# Go's build cache makes this a no-op when nothing changed.
built_fyne=0
if [ -z "${FYNE_CMD:-}" ]; then
    FYNE_CMD="$ROOT/.build/fyne"
    built_fyne=1
    mkdir -p "$ROOT/.build"
    echo "Building fork fyne tool -> ${FYNE_CMD#$ROOT/}"
    ( cd "$ROOT/third_party/fyne" && go build -o "$FYNE_CMD" ./cmd/fyne )
fi
if [ ! -x "$FYNE_CMD" ]; then
    echo "error: fyne tool not executable: $FYNE_CMD" >&2
    exit 1
fi
# The fork's dex must carry the system-bar hook; the upstream tool's does
# not. Only meaningful for an externally supplied FYNE_CMD — the default is
# built from third_party/fyne just above. (The fork stamps a tagged pseudo-
# version, not "(devel)", so do not match on the version value.)
if [ "$built_fyne" = "0" ] && ! "$FYNE_CMD" version 2>/dev/null | grep -q "fyne cli version:"; then
    echo "warning: $FYNE_CMD does not look like the fork's cmd/fyne;" >&2
    echo "         Android system-bar hiding will not work in the APK." >&2
fi

# For the libmpv-backed build, point cgo at the vendored headers/libs so the
# app .so links against libmpv (resolved at runtime from the APK lib dir).
if [ "$NOMPV" != "1" ] && [ "$mpv_required" = "1" ]; then
    if [ ! -f "$ABI_DIR/libmpv.so" ]; then
        echo "error: $ABI_DIR/libmpv.so not found." >&2
        echo "  Vendor the native libs first: ./vendor-android-libs.sh" >&2
        echo "  (see docs/ANDROID.md), or build without video: NOMPV=1 $0" >&2
        exit 1
    fi
    export CGO_CFLAGS="-I$VENDOR/include ${CGO_CFLAGS:-}"
    export CGO_LDFLAGS="-L$ABI_DIR ${CGO_LDFLAGS:-}"
fi

# apk_path: `fyne package` names the APK after the package's executable name,
# converting hyphens to underscores (tie-view -> tie_view.apk).
apk_path() {
    echo "$ROOT/cmd/$1/${1//-/_}.apk"
}

# build <app> packages cmd/<app>/ into cmd/<app>/<app>.apk. fyne resolves the
# icon relative to the package directory, so we run it from there.
build() {
    local app="$1" id
    id="$(app_id "$app")"

    local args=(package -os "$TARGET" --id "$id" -icon Icon.png)
    # Apps that don't ship libmpv must not link it either.
    if [ "$NOMPV" = "1" ] || ! needs_mpv "$app"; then
        args+=(-tags nompv)
    fi
    if [ "${RELEASE:-0}" = "1" ]; then
        args+=(--release)
    fi

    echo "Building $app for $TARGET (this may take a while on first compile)..."
    ( cd "$ROOT/cmd/$app" && "$FYNE_CMD" "${args[@]}" )
    local apk
    apk="$(apk_path "$app")"
    echo "  -> ${apk#$ROOT/}"

    # Inject libmpv + ffmpeg .so into the APK and re-sign.
    if [ "$NOMPV" != "1" ] && needs_mpv "$app"; then
        RELEASE="${RELEASE:-0}" "$ROOT/bundle-native-libs.sh" "$apk"
    fi
}

for app in "${APPS[@]}"; do
    build "$app"
done

echo
echo "APKs built:"
ls -1 "$ROOT"/cmd/*/*.apk 2>/dev/null
