"""Offers to install the StreamLib add-on, once, right after this one came in.

Kodi only updates an add-on by itself when it came from a repository. Installed
from a file it would stay on its first version, so this goes first.
"""
import xbmc
import xbmcaddon
import xbmcvfs

STREAMLIB = 'service.streamlib'


def offer():
    profile = xbmcvfs.translatePath(xbmcaddon.Addon().getAddonInfo('profile'))
    asked = profile + 'asked'
    if xbmcvfs.exists(asked):
        return
    # Kodi can only install what it has read from the list.
    xbmc.executebuiltin('UpdateAddonRepos', True)
    if xbmc.Monitor().waitForAbort(5):
        return
    xbmcvfs.mkdirs(profile)
    with xbmcvfs.File(asked, 'w') as file:
        file.write('1')
    xbmc.executebuiltin(f'InstallAddon({STREAMLIB})')


if not xbmc.getCondVisibility(f'System.HasAddon({STREAMLIB})'):
    offer()
