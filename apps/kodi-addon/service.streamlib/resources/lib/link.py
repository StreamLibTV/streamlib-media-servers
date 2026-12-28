"""This Kodi's link with a StreamLib account, and the only way out to StreamLib."""

import json
import os
import urllib.error
import urllib.parse
import urllib.request
import uuid

import xbmc
import xbmcaddon
import xbmcvfs

ADDON = xbmcaddon.Addon()
_TIMEOUT = 60


class Ended(Exception):
    """StreamLib ended this link, so there is nothing left to say to it."""


class Refused(Exception):
    """StreamLib refused, with words for the person at the screen."""


def _folder():
    # Of the profile that is in use: everyone in the house can have their own link.
    folder = xbmcvfs.translatePath(ADDON.getAddonInfo('profile'))
    xbmcvfs.mkdirs(folder)
    return folder


def _read(name):
    try:
        with open(os.path.join(_folder(), name), encoding='utf-8') as file:
            return json.load(file)
    except (OSError, ValueError):
        return None


def _write(name, value):
    path = os.path.join(_folder(), name)
    with open(path + '.new', 'w', encoding='utf-8') as file:
        json.dump(value, file)
    os.replace(path + '.new', path)


def token():
    return (_read('link.json') or {}).get('token')


def forget(which):
    """Only this very link: someone may just have made a new one."""
    if token() == which:
        os.remove(os.path.join(_folder(), 'link.json'))


def _server_id():
    known = _read('kodi.json')
    if not known:
        known = {'id': uuid.uuid4().hex}
        _write('kodi.json', known)
    return known['id']


def _ask(method, path, key=None, body=None):
    # A trial version of StreamLib has its own address in the add-on, with a key as its query.
    home = urllib.parse.urlsplit(ADDON.getSetting('address') or 'https://streamlib.tv')
    url = urllib.parse.urlunsplit((home.scheme, home.netloc, '/api/player-plugin/' + path, home.query, ''))
    headers = {'Content-Type': 'application/json', 'User-Agent': 'StreamLib for Kodi/' + ADDON.getAddonInfo('version')}
    if key:
        headers['Authorization'] = 'Bearer ' + key
    data = None if body is None else json.dumps(body).encode('utf-8')
    try:
        with urllib.request.urlopen(urllib.request.Request(url, data, headers, method=method), timeout=_TIMEOUT) as response:
            return json.load(response)
    except urllib.error.HTTPError as error:
        if error.code == 410:
            raise Ended() from None
        if error.code in (400, 413, 429):
            try:
                words = json.load(error)['error']
            except (ValueError, KeyError, TypeError):
                words = 'StreamLib refused this (%d).' % error.code
            raise Refused(words) from None
        raise


def connect(code):
    name = xbmc.getInfoLabel('System.FriendlyName') or 'Kodi'
    user = xbmc.getInfoLabel('System.ProfileName') or 'Kodi'
    answer = _ask('POST', 'link', body={'player': 'kodi', 'code': code, 'serverId': _server_id(), 'serverName': name, 'user': user})
    _write('link.json', {'token': answer['token']})


def disconnect():
    key = token()
    if key:
        try:
            _ask('DELETE', 'link', key)
        except Ended:
            pass
        forget(key)


def tell(key, message):
    _ask('POST', 'event', key, message)


def sync(key, titles, round, first, last):
    return _ask('POST', 'sync', key, {'titles': titles, 'round': round, 'first': first, 'last': last})
