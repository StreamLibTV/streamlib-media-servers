"""Sees what starts, pauses, stops and is watched to the end."""

import xbmc

from . import library
from .titles import is_watched


class Watching(xbmc.Player):
    """
    Kodi calls the `on...` methods on the thread that waits in `service.py`, so
    they only hand on what happened: `tell` gets the event, Kodi's item, and
    where playing stands in seconds.
    """

    def __init__(self, tell):
        super().__init__()
        self._tell = tell
        self._item = None
        self._position = self._length = 0.0
        self._paused = False

    def plays(self, kind, item_id):
        return self._item is not None and (self._item.get('type'), self._item.get('id')) == (kind, item_id)

    def look(self):
        """Once a second: after the stop Kodi no longer says where it was."""
        if self._item is None:
            return
        try:
            if self.isPlayingVideo():
                self._position, self._length = max(0.0, self.getTime()), self.getTotalTime()
        except RuntimeError:
            pass  # It stopped between the two questions.

    def _say(self, event):
        if self._item is not None:
            self._tell(event, self._item, self._position, self._length)

    def _finish(self, to_the_end=False):
        self._say('watched' if to_the_end or is_watched(self._position, self._length) else 'stop')
        self._item = None

    def onAVStarted(self):
        # The next of a playlist can start without a stop in between.
        self._finish()
        self._position, self._length, self._paused = 0.0, 0.0, False
        try:
            self._item = library.playing_item()
        except library.KodiError as error:
            xbmc.log('StreamLib: cannot read what is playing: %s' % error, xbmc.LOGWARNING)
        self.look()
        self._say('play')

    def onPlayBackPaused(self):
        self.look()
        self._paused = True
        self._say('pause')

    def onPlayBackResumed(self):
        self.look()
        if self._paused:
            self._paused = False
            self._say('resume')

    def onPlayBackSeek(self, time, seekOffset):
        self._position = time / 1000.0

    def onPlayBackStopped(self):
        self._finish()

    def onPlayBackEnded(self):
        self._finish(to_the_end=True)

    def onPlayBackError(self):
        self._finish()
