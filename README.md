# StreamLib at home

What keeps your own media server or player in step with [StreamLib](https://streamlib.tv), an app for tracking films and series. This is the source of the downloads StreamLib offers.

| Folder | What | Installing |
|---|---|---|
| `apps/jellyfin-plugin` | Plugin for Jellyfin 12 | Add `https://streamlib.tv/api/jellyfin-plugin/manifest.json` under Plugins in Jellyfin |
| `apps/emby-plugin` | Plugin for Emby 4.10 | StreamLib, Profile, Connections |
| `apps/kodi-addon` | Add-on for Kodi 19 and up | Add `https://streamlib.tv/kodi/` as a source in Kodi |
| `apps/helper` | Passes on requests to Radarr and Sonarr, on a Mac | StreamLib, Profile, Connections |

Profile, Connections in StreamLib shows every step, and the code that links the two.

- They open every connection themselves, so nothing at home has to be reachable from outside.
- They send how films and episodes stand: watched, when, where you stopped, and ratings if you turn that on. Videos and files stay with you.
- The keys of Radarr and Sonarr stay on your computer.

`apps/README.md` holds every message they exchange with StreamLib.

## Building

Each folder has a `release.sh` or `release.py` that makes its download in `public/api`. The plugins need Docker and Python, the helper needs Go, the add-on needs Python.

StreamLib is developed elsewhere and copied here with every new version, so a pull request cannot be merged here. Questions and mistakes are welcome at hello@streamlib.tv.

## License

GPL version 3, see `LICENSE`. As an additional permission under section 7, you may combine the Emby plugin with Emby Server and pass on the result.
