# Media servers and players at home

A plugin in someone's media server or player keeps it in step with StreamLib. It opens
every connection itself, so nothing at home has to be reachable.

| Folder | What |
|---|---|
| `jellyfin-plugin` | The plugin for Jellyfin 12. `release.sh` makes the download in `public/api/jellyfin-plugin` |
| `emby-plugin` | The same for Emby 4.10. `release.sh` makes the download in `public/api/emby-plugin` |
| `kodi-addon` | The add-on for Kodi 19 and up. `release.py` makes the download in `public/api/kodi` |
| `relay` | The Cloudflare Worker a plugin listens at |
| `helper` | A small program for a Mac that passes on requests to Radarr and Sonarr. `release.sh` makes the downloads in `public/api/helper`, `/helper.sh` puts them on a Mac, and `go test ./...` tests it |

Everyone can read the source of the plugins, the add-on and the helper at
https://github.com/StreamLibTV/streamlib-media-servers. After a new version of one of them,
`media-servers/copy.sh` puts it there. The relay is not in it.

## What a plugin says

Every request goes to `/api/player-plugin/<name>` as JSON. After linking it carries
`Authorization: Bearer <token>`. An answer of 410 means the link was ended in
StreamLib: forget the token and stop. Everything else that fails can be tried again.

**`POST link`**, without a token: trades the code someone typed for a link.

    { "player": "jellyfin", "code": "ABCD-EFGH", "serverId": "<32 hex>", "serverName": "Home", "user": "Name there" }
    { "token": "<43 characters>" }

A wrong code is a 400 with `error` in words for the person. `DELETE link` ends the link.

**`POST event`**: something started, paused, went on, stopped or was marked, in the
words of `src/lib/player-link/jellyfin.ts`. Only what changes, only about the linked person.

    { "NotificationType": "PlaybackStart | PlaybackProgress | PlaybackStop | UserDataSaved",
      "ItemType": "Movie | Episode", "ItemId": "x", "Name": "", "SeriesName": "", "SeasonNumber": 1, "EpisodeNumber": 1,
      "RunTimeTicks": 0, "PlaybackPositionTicks": 0, "IsPaused": false, "PlayedToCompletion": false,
      "Played": true, "SaveReason": "TogglePlayed",
      "Provider_imdb": "tt1", "Provider_tmdb": "1", "Provider_tvdb": "1" }

A tick is a ten millionth of a second. `Played` and `SaveReason` only count for `UserDataSaved`.

**`POST sync`**: how titles stand there. `round` is `all` for the whole library, in parts
of at most 500 titles and 2 MB with `first` and `last` set on those parts, or `some` for a few.

    { "round": "all", "first": true, "last": true, "titles": [
      { "kind": "movie", "tmdb": 603, "name": "The Matrix", "watched": true, "at": 1715025600, "episodes": null },
      { "kind": "show", "tmdb": 95396, "name": "Severance", "watched": false, "at": 0,
        "episodes": [[season, episode, "TMDB's number for the episode or 0", "1 when watched", "when, in seconds, or 0", "TheTVDB's number or 0, may be left out", "rating, may be left out"]] }],
      "can": ["places", "ratings"] }
    { "step": true, "look": true, "relay": { "url": "wss://…/listen", "key": "<64 hex>" },
      "changes": [{ "kind": "show", "tmdb": 95396, "season": 1, "episode": 2, "watched": true }],
      "ratings": [{ "kind": "movie", "tmdb": 603, "season": null, "episode": null, "rating": 8 }],
      "places": [{ "kind": "movie", "tmdb": 603, "season": null, "episode": null, "progress": 42, "at": 1798431000 }] }

- Mark what is in `changes`, then send those titles once more as `some`: only then StreamLib counts them as done.
- An episode without a number of TMDB or TheTVDB is left alone, because it may be counted in another way.
- `can` says what the plugin is able to do besides watched. Leave out what it cannot, and StreamLib does not offer it.
- A rating is 1 to 10, and 0 for none. Give it only with `ratings` in `can`; a film or show has it as `rating`. In an answer null takes it away. It counts as done like a mark.
- A place is where someone stopped on another player, in percent. Leave it when it was played there after `at`, or already stands about there. It is told once and needs no answer.
- Something that came into the library: send it as `some` a minute later, when it has its numbers.
- While `look` is false StreamLib keeps nothing the same and only counts, so send `all`, and `some` only for what came in.
- After an own mark, or something watched to the end, send that title as `some` when `look` is true.
- Send `all` when the server starts, once a day, and after two minutes or more without the relay.

**The relay**: open the WebSocket at `relay.url` with `Authorization: Bearer <relay.key>`, say nothing, and
ping it at protocol level. A message is `{ "titles": [{ "kind": "movie", "tmdb": 603 }] }`: send those as
`some`, or without titles send `all`. It never says what to change, so it needs no trust.

## What the helper says

The helper is linked like a plugin and listens at the same relay, but it has routes of
its own at `/api/helper/<name>`. The keys of Radarr and Sonarr stay on the computer: it says
only how titles stand. It never deletes anything there.

**`POST link`**: `{ "code": "ABCD-EFGH", "name": "Mac mini", "version": "1.0.0" }` gives `{ "token": "…" }`. `DELETE link` ends the link.

**`POST sync`**: when the relay calls, when something it follows changed, and every six hours.

    { "version": "1.0.0", "shows": "off | on | away | key", "films": "on",
      "titles": [{ "kind": "show", "tmdb": 95396, "tvdb": 371980, "state": {
        "added": true, "film": 0, "progress": 42, "doneAt": null, "stuck": false,
        "seasons": [{ "number": 1, "episodes": [[number, "title", "the day it airs or null", stands]] }] } }],
      "done": [{ "id": "<uuid>", "stop": false, "problem": "" }] }
    { "relay": { … }, "look": [{ "kind": "movie", "tmdb": 603, "tvdb": 0 }], "follow": [],
      "asks": [{ "id": "<uuid>", "stop": false, "kind": "show", "tmdb": 95396, "tvdb": 371980, "episodes": [[1, 2]] }] }

- `stands` and `film` are 0 for nothing, 1 for looked for, 2 for on its way and 3 for there.
- Look up what is in `look` and answer at once. Keep an eye on what is in `follow`, and say so only when it changed.
- Carry out what is in `asks` and say so in `done`. With `stop`, turn off what is not there yet. What could not be passed on because Radarr or Sonarr does not answer stays out of `done` and comes back.
- Sonarr knows shows and episodes by the numbers of TheTVDB, so `episodes` holds those.
