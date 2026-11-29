# SaveSync for muOS and KNULLI

SaveSync is a prototype for syncing RetroArch saves on the RG40XX V. It uses a separate boot card for each firmware and a shared exFAT SD2 card. The interface shows the sync result and records the details in `sync.log`.

## Build and configure

Download the package for your firmware from [GitHub Releases](https://github.com/joseasousa/muos-import/releases). Extract the archive and follow the paths in step 2.

GitHub Actions tests and packages each push and pull request. Pushing a release tag such as `v0.1.0` publishes both ARM64 packages and `SHA256SUMS`.

1. Build the packages with Go 1.23 or later, a Linux ARM64 C compiler, and SDL2 development files for that target. On ARM64 Linux with `pkg-config`, the headers, and the development library installed, run `./package.sh`. To cross-compile, set `CC` to the ARM64 compiler and configure `PKG_CONFIG_SYSROOT_DIR` and `PKG_CONFIG_LIBDIR` so `pkg-config` can find SDL2 in the ARM64 sysroot. Use a sysroot compatible with both firmwares. The binary uses the SDL2 library provided by the firmware at runtime.
2. Copy `dist/muos/MUOS/application/SaveSync` to `MUOS/application/` on the muOS storage. On the KNULLI storage, copy the `SaveSync` folder and `SaveSync.sh` from `dist/knulli/roms/ports/` to `roms/ports/`. Use a test SD2 card.
3. Launch SaveSync from the firmware menu. In **Configure**, select the SD2 root and confirm. If the `.savesync-card` marker is missing, SaveSync offers to create it. The scan is read-only and reports its findings on screen and in `sync.log`.
4. Close RetroArch and select **Sync**. Check the result on screen and the details in `sync.log` next to `config.json`. Select **Exit** to return to the firmware menu. Power off the device before swapping the SD1 boot card and run SaveSync on the other firmware before playing.

To configure SaveSync from a file, copy `config.example.json` to `config.json` next to the executable and fill in the absolute paths from your device. Run `./savesync -config config.json -action check` to validate the configuration. For CLI development, use `go build .` and `go test ./...`.

Existing configurations use their explicit paths until you save the SD2 from the interface. That enables `AutoDiscover` for regular saves and preserves the existing fields. Set it to `false` to return to explicit paths. SaveSync skips ambiguous matches and requires an existing, unambiguous destination before receiving a save.

## Additional systems

GB, GBC, and GBA have built-in profiles. To add another system, use the same profile identifier on both boot cards. For example, add this to `config.json`:

```json
{
  "Systems": {
    "Snes9x": {"ROMDirectory": "SNES", "ROMExtensions": [".sfc", ".smc"], "SaveExtensions": [".srm"]}
  },
  "Cores": {
    "Snes9x": {"Saves": "/path/to/saves"}
  }
}
```

In automatic mode only `Systems` is required. In explicit mode, set the actual save path in `Cores` for each firmware. `ROMDirectory` is optional and relative to the ROM library. Use it to distinguish shared extensions such as `.bin`. The most specific matching folder wins. Ties are skipped and logged. For ZIP archives, specify the extension of the ROM inside and include only one recognized ROM.

Profiles support single-file saves that share the ROM or ZIP base name. Use the same ROM, ROM extension, profile identifier, save extension, and save format on both sides. `SaveExtensions` defaults to `.srm`, `.sav`, and `.rtc`. Validate additional formats with disposable saves.

## Backups and conflicts

SaveSync stores its data under `SaveSync/` on the SD2 card. The manifest records where each file came from and when it was modified. When both sides change a save, the most recent change wins. Ties require a manual choice. Keep the device clock accurate. From a terminal on the device, run the following commands to list backups and conflicts or restore a backup.

```sh
./savesync -config config.json -action list
./savesync -config config.json -action restore -key 'KEY' -hash HASH -confirm
```

## Save states and device validation

Keep save state syncing disabled until you validate both builds with disposable data. For testing, set `States` for the core, use the same identifier for the RetroArch and core combination in `StateProfile` on both sides, and set `BuildFiles` to the paths and SHA-256 hashes of the local executables and cores. Add the hashes of existing save states whose origin you have verified to `ApprovedStates`. SaveSync recognizes `.state`, `.state.auto`, and slots 1 through 999. If RetroArch loads the automatic slot at startup, the game may resume directly from that state.

In **Backups and conflicts**, choose a version with **A**, review the details, and choose **Restore**. Close RetroArch before confirming. SaveSync backs up the save it replaces and logs the result in `sync.log`. On the RG40XX V, verify launch, SDL2 rendering, button navigation, save discovery, and return to the firmware menu. Also test save state loading and recovery after an interrupted write on the exFAT SD2 card.
