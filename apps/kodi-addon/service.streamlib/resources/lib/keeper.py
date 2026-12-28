"""
Keeps one link going. One thread tells StreamLib what happened here, in order,
and compares titles. The other listens at the relay, which only says which
titles to look at. What to do with them comes from StreamLib itself.
"""

import json
import queue
import random
import socket
import threading
import time

import websocket
import xbmc

from . import library, link
from .titles import parts_of

_QUIET = 1
_LONGEST_WAIT = 20
_LONG_AWAY = 120
_DAY = 24 * 3600
_ALL = object()


def _log(text, level=xbmc.LOGINFO):
    xbmc.log('StreamLib: ' + text, level)


class Keeper:
    def __init__(self, token, on_ended):
        self._token = token
        self._on_ended = on_ended
        self._work = queue.Queue()
        self._stop = threading.Event()
        self._relay = None
        self._relay_known = threading.Event()
        self._socket = None
        self._own_marks = {}
        self.looks = False
        self._threads = [threading.Thread(target=work, name='StreamLib', daemon=True) for work in (self._keep, self._listen)]
        self.look(None)
        for thread in self._threads:
            thread.start()

    def tell(self, message):
        self._work.put(message)

    def look(self, title):
        """Compare this film or show, or with None the whole library."""
        self._work.put(_ALL if title is None else title)

    def is_own_mark(self, kind, item_id, watched):
        """Whether Kodi only reports what we marked ourselves."""
        own = self._own_marks.pop((kind, item_id), None)
        return own is not None and own[0] == watched and time.time() - own[1] < 60

    def stop(self):
        self._stop.set()
        self._relay_known.set()
        self._work.put(None)
        self._hang_up()
        for thread in self._threads:
            thread.join(2)

    def _hang_up(self):
        """At once: a proper goodbye waits for an answer, and Kodi allows five seconds to stop."""
        app = self._socket
        if app is None:
            return
        app.keep_running = False
        try:
            app.sock.sock.shutdown(socket.SHUT_RDWR)
        except (AttributeError, OSError):
            pass  # It was not connected.

    # Telling and comparing

    def _keep(self):
        titles, everything, since = set(), False, 0
        next_day = time.time() + _DAY
        try:
            while not self._stop.is_set():
                waiting = everything or titles
                try:
                    if waiting and time.time() - since > _LONGEST_WAIT:
                        raise queue.Empty
                    # Titles wait for a quiet moment, so marking a season is one question.
                    work = self._work.get(timeout=_QUIET if waiting else 60)
                except queue.Empty:
                    if waiting:
                        only = None if everything else frozenset(titles)
                        titles, everything = set(), False
                        self._try(lambda: self._compare(only))
                    elif time.time() > next_day:
                        next_day = time.time() + _DAY
                        self.look(None)
                    continue
                if work is None:
                    return
                if isinstance(work, dict):
                    self._try(lambda: link.tell(self._token, work))
                    continue
                since = since if waiting else time.time()
                if work is _ALL:
                    everything = True
                else:
                    titles.add(work)
        except link.Ended:
            _log('the link was ended in StreamLib')
            self._on_ended(self._token)

    def _try(self, work):
        """Three tries. What still fails is found again when the whole library is compared."""
        for attempt in (1, 2, 3):
            try:
                return work()
            except link.Ended:
                raise
            except link.Refused as error:
                return _log('refused: %s' % error, xbmc.LOGWARNING)
            except Exception as error:  # Whatever it is, the add-on has to go on.
                if attempt == 3:
                    return _log('could not reach StreamLib: %s' % error, xbmc.LOGWARNING)
                if self._stop.wait(attempt * 5):
                    return None

    def _marked(self, kind, item_id, watched):
        self._own_marks[kind, item_id] = (watched, time.time())

    def _compare(self, only):
        parts, touched = parts_of(library.read(only)), set()
        for index, part in enumerate(parts):
            answer = link.sync(self._token, part, 'some' if only else 'all', index == 0, index == len(parts) - 1)
            self.looks = answer.get('look') is True
            if answer.get('relay'):
                self._relay = answer['relay']
                self._relay_known.set()
            touched |= library.apply(answer['changes'], answer.get('ratings') or [], self._marked)
            library.go_on(answer.get('places') or [])
        # Tell how it stands now, so StreamLib knows what arrived.
        if touched:
            for part in parts_of(library.read(touched)):
                link.sync(self._token, part, 'some', False, False)
        _log('compared %d titles, marked %d' % (sum(map(len, parts)), len(touched)))

    # Listening

    def _hear(self, _, text):
        try:
            titles = json.loads(text)['titles']
            keys = [(title['kind'], int(title['tmdb'])) for title in titles]
        except (ValueError, KeyError, TypeError):
            return  # Not from StreamLib.
        for key in keys or [None]:
            self.look(key)

    def _listen(self):
        self._relay_known.wait()
        failures, away = 0, None
        while not self._stop.is_set():
            opened = threading.Event()

            def on_open(_, since=away):
                opened.set()
                _log('listening for news')
                if since is not None and time.time() - since > _LONG_AWAY:
                    self.look(None)

            self._socket = websocket.WebSocketApp(
                self._relay['url'], header=['Authorization: Bearer ' + self._relay['key']], on_open=on_open, on_message=self._hear
            )
            try:
                self._socket.run_forever(ping_interval=50, ping_timeout=20)
            except Exception as error:  # A listener that is gone comes back below.
                _log('the relay is away: %s' % error, xbmc.LOGDEBUG)
            if opened.is_set():
                failures, away = 0, None
            away = away or time.time()
            self._stop.wait(min(300, 2 << min(failures, 8)) * random.uniform(0.75, 1.25))
            failures += 1
