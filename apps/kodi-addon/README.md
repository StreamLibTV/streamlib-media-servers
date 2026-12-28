# StreamLib for Kodi

An add-on that keeps Kodi and StreamLib in step, over the messages in `../README.md`.

- `service.streamlib/` is the add-on. `resources/lib/titles.py` has no Kodi in it.
- `repository.streamlib/` is what someone installs: it offers to install the add-on, and Kodi updates it from there.
  An add-on that was installed from a file is never updated, so people do not install `service.streamlib` that way.
- `release.py` makes the downloads in `public/api/kodi`. In Kodi the source is `https://streamlib.tv/kodi/`.
- Tests: `python3 -m unittest discover -s apps/kodi-addon/tests`
- In a real Kodi on Linux: `apt-get install kodi xvfb`, link `service.streamlib` into `~/.kodi/addons`, start Kodi and enable it with JSON-RPC (`Addons.SetAddonEnabled`, port 9090).
- Another StreamLib than streamlib.tv: paste its address in Kodi where the code goes. It then asks for the code.
- Titles go by their numbers (IMDb, TMDB, TheTVDB), never by name. Without a number nothing is told.
- Kodi reports a watch from nine tenths on. It does not say when something was rated, so when both sides changed StreamLib's rating stays.
