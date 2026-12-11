# Parcel roadmap

## Project idea

Parcel is a lightweight catalog for sharing app builds. It gives a team one place to register an app, upload a build, and find the right file for QA, staging, or production. One catalog app can have several Android package IDs, and teams can share a rebuild without having to bump its version code.

The first release focuses on Android APKs. The goal is a simple flow: **create an app → upload an APK → share the build**.

## Done

- **Catalog:** shows real apps from SQLite above grayscale sample entries. Stored apps link to their detail pages and show their Android package status.
- **App creation:** open **⋮ → New** in the catalog. Only the name is required. An optional Android package ID can be added during creation; if the label is blank, the package ID is used as the label.
- **App details:** `/apps/{uid}` shows the name, creation date, Android packages, and recent upload records, newest first. The page can display existing upload records, but there is no upload flow yet.
- **Storage foundation:** Parcel creates `data/data.db` on startup, with tables for apps, platforms, builds, and uploads. The schema supports multiple package IDs per app and repeated version codes. App, platform, and build IDs use NanoID; upload IDs use UUID v4. Git ignores `data/`.

## Next: upload an APK

- Add an upload action to the app detail page. Read the Android package ID, version code, and version name from the APK.
- If the app has no package, register the detected one. If the package belongs to another app, reject the upload. If the app already has packages and the APK introduces a new one, ask for confirmation before adding it.
- Save the file as `data/uploads/<app-uid>/apk/<uuid-v4>.apk`. Record the original filename, stored path, size, SHA-256, and upload time. Keep the build and upload records consistent with the saved file.
- Return to the app detail page with the new upload at the top. Show a clear error if an APK is invalid or cannot be saved.

## Later

- **Share builds:** add a download link for a specific build and decide what access controls are needed before sharing outside the team.
- **Browse build history:** group builds by package and show version details and release notes.
- **Out of scope for the first release:** iOS and web builds, signing, and automated distribution.
