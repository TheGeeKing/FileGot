# In-app updates from signed GitHub releases

FileGot reads the latest GitHub release at most once a day at startup, and on demand from Help. It never installs without being asked. Only Windows installs in place; macOS and Linux open the release page, because replacing an app bundle or a system install needs its own design.

The release job lists every zip in `SHA256SUMS` and signs that list with Ed25519. The app embeds the public key (`internal/update/release_key.pub`) and installs a zip only when its checksum is in a validly signed list under the expected versioned name. A checksum alone would be replaceable together with the files. The signature does not protect against a compromised build job, since that job's output is what gets signed, and it is not Windows code signing.

Windows cannot overwrite a running program but can rename it, so the old one is moved to a `.filegot-old` file and removed at a later start. We wrote this in `internal/update` with the standard library instead of adding a self-update dependency. Only `FileGot.exe` is replaced: the zip also holds `tools/MediaInfo.exe`, which an update leaves as it is.

Versions `0.0.1` (what a local `fyne package` stamps) and empty (`go run`) are development builds and are never offered an update.

## Setting up the signing key

Until a key exists, releases carry checksums only and the app cannot install them. Once, from the repository root:

```powershell
go run ./internal/update/signtool keygen -out "$HOME\filegot-update.key"
Get-Content "$HOME\filegot-update.key" | gh secret set UPDATE_SIGNING_KEY
```

Commit `internal/update/release_key.pub` and back up the private key somewhere safe. Installed copies trust only that key: if it is lost or changed, users have to update by hand once.
