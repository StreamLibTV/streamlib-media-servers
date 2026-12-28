"""Kodi's own video library: what is watched and rated there, and changing that."""

import json

import xbmc

from .titles import go_on_at, titles_of, tmdb_of

_STATE = ['uniqueid', 'title', 'playcount', 'lastplayed', 'userrating']
_NAMES = {'movie': 'Movie', 'episode': 'Episode', 'show': 'TVShow'}
_IDS = {'movie': 'movieid', 'episode': 'episodeid', 'show': 'tvshowid'}
_WANTED = {
    'movie': _STATE,
    'episode': _STATE + ['showtitle', 'season', 'episode', 'tvshowid'],
    'show': ['uniqueid', 'title', 'userrating'],
}
# A large library comes in pages, so that Kodi's screen keeps moving.
_PAGE = 500


class KodiError(Exception):
    pass


def rpc(method, **params):
    answer = json.loads(xbmc.executeJSONRPC(json.dumps({'jsonrpc': '2.0', 'id': 1, 'method': method, 'params': params})))
    if 'error' in answer:
        raise KodiError('%s: %s' % (method, answer['error'].get('message')))
    return answer.get('result')


def _all(kind, **which):
    method, found, start = 'VideoLibrary.Get%ss' % _NAMES[kind], [], 0
    while True:
        page = rpc(method, properties=_WANTED[kind], limits={'start': start, 'end': start + _PAGE}, **which)
        found.extend(page.get(_NAMES[kind].lower() + 's') or [])
        start += _PAGE
        if start >= page['limits']['total']:
            return found


def playing_item():
    """The video that is playing, with its numbers, or None."""
    for player in rpc('Player.GetActivePlayers'):
        if player.get('type') == 'video':
            wanted = ['uniqueid', 'title', 'showtitle', 'season', 'episode', 'tvshowid']
            return rpc('Player.GetItem', playerid=player['playerid'], properties=wanted)['item']
    return None


def item_of(kind, item_id):
    """One film or episode, or None when it is gone."""
    try:
        item = rpc('VideoLibrary.Get%sDetails' % _NAMES[kind], properties=_WANTED[kind], **{_IDS[kind]: item_id})[_NAMES[kind].lower() + 'details']
    except KodiError:
        return None
    return dict(item, type=kind, id=item_id)


def key_of(item):
    """The film or show StreamLib compares for this item, as (kind, TMDB's number), or None."""
    of, kind = item, item.get('type')
    if kind == 'episode':
        show = item.get('tvshowid')
        of = item_of('show', show) if isinstance(show, int) and show > 0 else None
        kind = 'show'
    tmdb = tmdb_of(of) if of else 0
    return (kind, tmdb) if tmdb and kind in ('movie', 'show') else None


def _of_titles(only):
    """The films, shows and episodes in Kodi of these titles, or of all."""
    movies = shows = episodes = []
    if only is None:
        return _all('movie'), _all('show'), _all('episode')
    if any(kind == 'movie' for kind, _ in only):
        movies = [movie for movie in _all('movie') if ('movie', tmdb_of(movie)) in only]
    if any(kind == 'show' for kind, _ in only):
        shows = [show for show in _all('show') if ('show', tmdb_of(show)) in only]
        episodes = [episode for show in shows for episode in _all('episode', tvshowid=show['tvshowid'])]
    return movies, shows, episodes


def read(only=None):
    return titles_of(*_of_titles(only))


def _copies(wanted):
    """Every copy in Kodi of these, by (kind, TMDB's number, season, episode)."""
    movies, shows, episodes = _of_titles({(one['kind'], one['tmdb']) for one in wanted}) if wanted else ([], [], [])
    show_of = {show['tvshowid']: tmdb_of(show) for show in shows}
    items = {}
    for show in shows:
        items.setdefault(('show', show_of[show['tvshowid']], None, None), []).append(('show', show))
    for movie in movies:
        items.setdefault(('movie', tmdb_of(movie), None, None), []).append(('movie', movie))
    for episode in episodes:
        items.setdefault(('show', show_of[episode['tvshowid']], episode['season'], episode['episode']), []).append(('episode', episode))
    return lambda one: items.get((one['kind'], one['tmdb'], one.get('season'), one.get('episode')), [])


def _set(kind, item_id, **values):
    rpc('VideoLibrary.Set%sDetails' % _NAMES[kind], **dict(values, **{_IDS[kind]: item_id}))


def apply(changes, ratings, marked):
    """
    Mark and rate what StreamLib asks, in every copy. `marked` hears of each mark just
    before, since Kodi reports our own marks too. Answers the titles touched.
    """
    copies, touched = _copies(changes + ratings), set()
    for change in changes:
        for kind, item in copies(change):
            watched, item_id = change['watched'], item[_IDS[kind]]
            touched.add((change['kind'], change['tmdb']))
            if ((item.get('playcount') or 0) > 0) == watched:
                continue
            marked(kind, item_id, watched)
            # The place halfway goes too, as when someone marks it in Kodi.
            _set(kind, item_id, playcount=int(watched), resume={'position': 0})
    for change in ratings:
        for kind, item in copies(change):
            touched.add((change['kind'], change['tmdb']))
            rating = change['rating'] or 0
            if (item.get('userrating') or 0) != rating:
                _set(kind, item[_IDS[kind]], userrating=rating)
    return touched


def go_on(places):
    """Set where someone stopped on another player."""
    copies = _copies(places)
    for place in places:
        for kind, item in copies(place):
            item_id = item[_IDS[kind]]
            wanted = ['resume', 'runtime', 'streamdetails', 'lastplayed']
            details = rpc('VideoLibrary.Get%sDetails' % _NAMES[kind], properties=wanted, **{_IDS[kind]: item_id})[_NAMES[kind].lower() + 'details']
            position, total = go_on_at(details, place)
            if position:
                _set(kind, item_id, resume={'position': position, 'total': total})
