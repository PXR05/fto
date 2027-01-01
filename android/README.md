# FTO Android

Native Android client (`dev.pxr0.fto`) for [FTO](../README.md), built with Jetpack Compose on top of the Go transfer core compiled through `gomobile` in [`mobile/`](../mobile).

## Install

Download `fto-android-universal.apk` from [Releases](https://github.com/PXR05/fto/releases). It targets Android 8.0 (API 26) and newer and bundles `arm64-v8a`, `armeabi-v7a`, and `x86_64` libraries in one APK.

After installing, you can update from inside the app by opening Settings and tapping Check update.

## Variants

- **`foss` (GitHub APKs)**: Built without Firebase/GMS. Includes the built-in GitHub Releases updater (`REQUEST_INSTALL_PACKAGES`) and UnifiedPush support.
- **`gms` (Google Play Store `.aab`)**: Play-compliant build using Firebase Cloud Messaging (with UnifiedPush fallback). Excludes the in-app self-updater and `REQUEST_INSTALL_PACKAGES`, and packages uncompressed 16 KB-aligned native libraries for App Bundle delivery.

## Permissions

The app asks for Camera access when scanning transfer or pairing QR codes, and Notification permission on Android 13+ so active transfers stay visible in the shade. Install unknown apps (`REQUEST_INSTALL_PACKAGES`) is requested only by the `foss` APK build when installing an in-app update.

## Build from Source

Building requires Go matching the root [`go.mod`](../go.mod), JDK 17 or newer (CI uses JDK 21), Android SDK API 36, and the Android NDK with `ANDROID_HOME` and `ANDROID_NDK_HOME` set.

First compile the Go bridge into `android/app/libs/ftocore.aar` from the repository root:

```bash
MOBILE_VER="$(go list -m -f '{{.Version}}' golang.org/x/mobile)"
go install "golang.org/x/mobile/cmd/gomobile@${MOBILE_VER}"
go install "golang.org/x/mobile/cmd/gobind@${MOBILE_VER}"
gomobile init

mkdir -p android/app/libs
gomobile bind \
  -target=android/arm64,android/arm,android/amd64 \
  -androidapi 26 \
  -ldflags="-checklinkname=0 -X fto/internal/config.BuildChannel=release" \
  -o android/app/libs/ftocore.aar \
  ./mobile
```

Then run unit tests and build the target variant:

```bash
cd android
# GitHub release APKs (foss flavor, with built-in updater):
./gradlew testFossDebugUnitTest testGmsDebugUnitTest assembleFossRelease

# Google Play Store App Bundle (gms flavor, no self-updater; separate invocation required):
./gradlew bundleGmsRelease
```

To enable FCM in `gms` builds, place `google-services.json` in `android/app/src/gms/`. Without it, the build still succeeds and automatically falls back to UnifiedPush at runtime.

## Release Signing

When no release keystore is configured, `assembleFossRelease` / `assembleGmsRelease` fall back to debug signing so local APKs can still be installed right away. `bundleGmsRelease` requires a release keystore and fails fast if one is not configured. Set `ANDROID_KEYSTORE_PATH` (or `ANDROID_KEYSTORE_BASE64` in GitHub Actions), `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, and `ANDROID_KEY_PASSWORD` (or place them in `android/keystore.properties`, which is gitignored).
