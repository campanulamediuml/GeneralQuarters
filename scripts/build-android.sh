#!/usr/bin/env bash
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
TOOLCHAIN="$ROOT/.gq/android-toolchain"

if [[ -x "$TOOLCHAIN/jdk/Contents/Home/bin/java" ]]; then
  export JAVA_HOME="$TOOLCHAIN/jdk/Contents/Home"
elif [[ -x "$TOOLCHAIN/jdk/bin/java" ]]; then
  export JAVA_HOME="$TOOLCHAIN/jdk"
fi

export ANDROID_HOME="${ANDROID_HOME:-$TOOLCHAIN/sdk}"
export ANDROID_SDK_ROOT="$ANDROID_HOME"
export ANDROID_USER_HOME="$TOOLCHAIN/android-user-home"
export GRADLE_USER_HOME="$TOOLCHAIN/gradle-home"

mkdir -p "$ANDROID_USER_HOME" "$GRADLE_USER_HOME"
cd "$ROOT/android"
if [[ -x "$TOOLCHAIN/gradle-8.9/bin/gradle" ]]; then
  GRADLE="$TOOLCHAIN/gradle-8.9/bin/gradle"
else
  GRADLE="$ROOT/android/gradlew"
fi
"$GRADLE" --no-daemon assembleDebug lintDebug

mkdir -p "$ROOT/artifacts/android"
cp "$ROOT/android/app/build/outputs/apk/debug/app-debug.apk" \
  "$ROOT/artifacts/android/GeneralQuarters-1.1.apk"
printf 'APK: %s\n' "$ROOT/artifacts/android/GeneralQuarters-1.1.apk"
