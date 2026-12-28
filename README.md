<p align="center">
  <a href="https://streamlib.tv"><img src="banner.png" width="100%" alt="StreamLib. Your server at home, in step with StreamLib. For Jellyfin, Emby, Kodi, Radarr and Sonarr."></a>
</p>

<p align="center">
  <a href="#jellyfin"><b>Jellyfin</b></a> &nbsp;·&nbsp;
  <a href="#emby"><b>Emby</b></a> &nbsp;·&nbsp;
  <a href="#kodi"><b>Kodi</b></a> &nbsp;·&nbsp;
  <a href="#radarr-and-sonarr"><b>Radarr and Sonarr</b></a> &nbsp;·&nbsp;
  <a href="#what-leaves-your-home"><b>Privacy</b></a> &nbsp;·&nbsp;
  <a href="#building-it-yourself"><b>Building</b></a>
</p>

[StreamLib](https://streamlib.tv) keeps track of the films and series you watch. With one of these at home it does so by itself:

- **Press play** and StreamLib checks you in.
- **Watched** is the same on both sides.
- **See what is on your server**, right at Where to watch.
- **Nothing has to be opened up.** Your server needs no way in from outside.

## Get it

| For | You need | Get it | Newer versions |
|---|---|---|---|
| **Jellyfin** | Jellyfin 12 or newer | [Add an address](#jellyfin) | Through Jellyfin |
| **Emby** | Emby 4.10, no Premiere | [Download the plugin](https://streamlib.tv/api/emby-plugin/streamlib.zip) | Download it again |
| **Kodi** | Kodi 19 or newer | [Add a source](#kodi) | Through Kodi |
| **Radarr and Sonarr** | A Mac with macOS 13 or newer | [Paste one line](#radarr-and-sonarr) | Paste the line again |

Every one of them asks for a code. You get it in StreamLib, under **Profile**, **Connections**, where each step is shown as well. A code works once, for ten minutes.

### Jellyfin

1. Open **Dashboard**, **Plugins**, **Manage Repositories**, **New Repository**. Name it StreamLib and paste this address:
   ```
   https://streamlib.tv/api/jellyfin-plugin/manifest.json
   ```
2. Go back to **Plugins**, open **StreamLib** and press **Install**.
3. Restart Jellyfin.
4. Open **StreamLib** under **Plugins**, press **Settings**, choose who you are there, fill in the code and press **Link**.

### Emby

1. [Download the plugin](https://streamlib.tv/api/emby-plugin/streamlib.zip) and open the download.
2. In Emby, open **Dashboard**, press the three dots, then **Get Server Info**. It names the data folder.
3. Move `StreamLib.Emby.dll` to the folder `plugins` in there, and restart Emby.
4. Open **Plugins**, press **StreamLib**, choose who you are there, fill in the code and press **Save**.

### Kodi

1. Open **Settings**, **File manager**, **Add source**. Choose **None**, type this address and name it StreamLib:
   ```
   https://streamlib.tv/kodi/
   ```
2. In **Settings**, open **Add-ons**, then **Install from zip file**. Choose **StreamLib** and the file in it.
3. A moment later Kodi asks to download StreamLib. Choose **Yes**.
4. Open **Add-ons**, **Program add-ons**, **StreamLib**, and type the code.

Films and shows have to be in the Kodi library. It does not recognize loose files.

### Radarr and Sonarr

A small helper passes on what you request in StreamLib: a film, a season or a single episode.

1. On the Mac they run on, paste this in **Terminal**:
   ```sh
   curl -fsSL 'https://streamlib.tv/helper.sh' | sh
   ```
2. A page opens in your browser. Fill in the code, and choose the folder and the quality for new titles.
3. Press **Connect to StreamLib**.

To remove it, paste the same line with `-s remove` behind it.

## What leaves your home

| Goes to StreamLib | Stays at home |
|---|---|
| The name of your server, and who you are on it | Videos, files and folders |
| Which films and episodes you have | What others on your server watch |
| What you watched, when, and where you stopped | The keys of Radarr and Sonarr |
| Your ratings, if you turn that on | |

Every connection starts at your side. A code ties one person on the server to one StreamLib account, and you can end the link at any time in StreamLib. More is in the [privacy policy](https://streamlib.tv/privacy).

## Building it yourself

| Folder | What | Makes the download | Needs |
|---|---|---|---|
| [`apps/jellyfin-plugin`](apps/jellyfin-plugin) | C# plugin | `release.sh "What is new"` | Docker, Python |
| [`apps/emby-plugin`](apps/emby-plugin) | C# plugin | `release.sh` | Docker, Python |
| [`apps/kodi-addon`](apps/kodi-addon) | Python add-on | `release.py` | Python |
| [`apps/helper`](apps/helper) | Go program | `release.sh` | Go |

The downloads end up in `public/api`. Every message they exchange with StreamLib is written down in [`apps/README.md`](apps/README.md).

## Questions

Something wrong, or an idea? Write to [hello@streamlib.tv](mailto:hello@streamlib.tv). StreamLib is developed elsewhere and copied here with every new version, so a pull request cannot be merged here.

## License

[GPL version 3](LICENSE). As an additional permission under section 7, you may combine the Emby plugin with Emby Server and pass on the result.

<sub>StreamLib is not affiliated with Jellyfin, Emby, Kodi, Radarr or Sonarr.</sub>
