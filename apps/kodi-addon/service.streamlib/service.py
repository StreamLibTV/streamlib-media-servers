"""Runs for as long as Kodi does."""

import json

import xbmc

from resources.lib import library, link
from resources.lib.keeper import Keeper
from resources.lib.titles import message
from resources.lib.watching import Watching

CHANGED = 'Other.link_changed'


class Service(xbmc.Monitor):
    def __init__(self):
        super().__init__()
        self.keeper = None
        self.watching = Watching(self.on_playing)
        self._added = False

    def relink(self):
        """Start with the link there is now, or stop when there is none."""
        self.end()
        token = link.token()
        if token:
            self.keeper = Keeper(token, link.forget)

    def end(self):
        if self.keeper:
            self.keeper.stop()
        self.keeper = None

    def _tell(self, event, item, position=0.0, length=0.0):
        said = message(event, item, position, length)
        if said:
            self.keeper.tell(said)

    def _look(self, item):
        key = library.key_of(item) if self.keeper.looks else None
        if key:
            self.keeper.look(key)

    def on_playing(self, event, item, position, length):
        if not self.keeper:
            return
        self._tell(event, item, position, length)
        if event == 'watched':
            self._look(item)

    def onNotification(self, sender, method, data):
        if sender == link.ADDON.getAddonInfo('id') and method == CHANGED:
            self.relink()
        elif self.keeper and method == 'VideoLibrary.OnUpdate':
            self._on_update(json.loads(data))
        elif self.keeper and method == 'VideoLibrary.OnScanFinished' and self._added:
            self._added = False
            self.keeper.look(None)

    def _on_update(self, said):
        about = said.get('item') or {}
        kind, item_id, count = about.get('type'), about.get('id'), said.get('playcount')
        self._added = self._added or said.get('added') is True
        if kind in ('movie', 'episode', 'tvshow') and count is None and said.get('added') is not True:
            # It may be a rating: Kodi does not say what changed.
            item = library.item_of({'tvshow': 'show'}.get(kind, kind), item_id) if self.keeper.looks else None
            if item:
                self._look(item)
            return
        if count is None or kind not in ('movie', 'episode'):
            return
        # What was just watched is told once the player says that it stopped.
        if self.keeper.is_own_mark(kind, item_id, count > 0) or self.watching.plays(kind, item_id):
            return
        item = library.item_of(kind, item_id)
        if item:
            if count > 0:
                self._tell('marked', item)
            self._look(item)


if __name__ == '__main__':
    service = Service()
    service.relink()
    while not service.waitForAbort(1):
        service.watching.look()
    service.end()
