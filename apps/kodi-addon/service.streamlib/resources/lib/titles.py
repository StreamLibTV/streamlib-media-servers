"""Films and episodes in the words StreamLib takes (apps/README.md). No Kodi in here."""

import re
import time

_PATTERNS = {
    'imdb': re.compile(r'^tt\d{1,12}$'),
    'tmdb': re.compile(r'^[1-9]\d{0,8}$'),
    'tvdb': re.compile(r'^[1-9]\d{0,8}$'),
}
_KINDS = {'movie': 'Movie', 'episode': 'Episode'}
_EVENTS = {'play': 'PlaybackStart', 'resume': 'PlaybackProgress', 'pause': 'PlaybackProgress', 'stop': 'PlaybackStop', 'watched': 'PlaybackStop', 'marked': 'UserDataSaved'}
_TICKS = 10000000

# From here on it counts as watched, which is where Kodi itself draws the line.
WATCHED_FROM = 0.9


def ids_of(item):
    """The numbers in Kodi's `uniqueid` that StreamLib can use."""
    unique = item.get('uniqueid') or {}
    values = {source: str(unique.get(source) or '').strip() for source in _PATTERNS}
    return {source: value for source, value in values.items() if _PATTERNS[source].match(value)}


def tmdb_of(item):
    return int(ids_of(item).get('tmdb', 0))


def _number(value):
    # Kodi says -1 for a season or episode it does not know.
    return value if isinstance(value, int) and value >= 0 else None


def is_watched(position, length):
    return length > 0 and position / float(length) >= WATCHED_FROM


def message(event, item, position=0.0, length=0.0):
    """
    What StreamLib is told, or None for what it has no use for: music, live
    television, a home video, and whatever has no number to know it by.
    """
    ids = ids_of(item)
    if item.get('type') not in _KINDS or not ids:
        return None
    said = {
        'NotificationType': _EVENTS[event],
        'ItemType': _KINDS[item['type']],
        'ItemId': str(item.get('id') or ids.get('imdb') or ids.get('tmdb') or ids.get('tvdb')),
        'Name': item.get('title') or item.get('label') or '',
        'IsPaused': event == 'pause',
        'PlayedToCompletion': event == 'watched',
    }
    if item['type'] == 'episode':
        said.update(SeriesName=item.get('showtitle') or '', SeasonNumber=_number(item.get('season')), EpisodeNumber=_number(item.get('episode')))
    if event == 'marked':
        said.update(Played=True, SaveReason='TogglePlayed')
    elif length > 0:
        said.update(RunTimeTicks=int(length * _TICKS), PlaybackPositionTicks=int(max(0, position) * _TICKS))
    said.update({'Provider_%s' % source: value for source, value in ids.items()})
    return said


def seconds_of(lastplayed):
    """Kodi writes the time on its own clock, "2026-12-28 21:00:00". 0 when it is not there."""
    parts = re.match(r'^(\d{4})-(\d\d)-(\d\d) (\d\d):(\d\d):(\d\d)$', lastplayed or '')
    if not parts:
        return 0
    try:
        return max(0, int(time.mktime(tuple(int(part) for part in parts.groups()) + (0, 0, -1))))
    except (OverflowError, ValueError):
        return 0


def _rating(item):
    rating = item.get('userrating')
    return rating if isinstance(rating, int) and 1 <= rating <= 10 else 0


def _state(item):
    watched = (item.get('playcount') or 0) > 0
    return watched, seconds_of(item.get('lastplayed')) if watched else 0


def titles_of(movies, shows, episodes):
    """The library as StreamLib compares it. A film or episode that is there twice counts as one."""
    films = {}
    for movie in movies:
        tmdb = tmdb_of(movie)
        if not tmdb:
            continue
        watched, at = _state(movie)
        film = films.setdefault(tmdb, {'kind': 'movie', 'tmdb': tmdb, 'name': movie.get('title') or '', 'watched': False, 'at': 0, 'rating': 0, 'episodes': None})
        film.update(watched=film['watched'] or watched, at=max(film['at'], at), rating=film['rating'] or _rating(movie))
    of_show = {show['tvshowid']: tmdb_of(show) for show in shows}
    series = {tmdb_of(show): {'title': show.get('title') or '', 'rating': _rating(show), 'episodes': {}} for show in shows if tmdb_of(show)}
    for episode in episodes:
        show = series.get(of_show.get(episode.get('tvshowid'), 0))
        season, number = _number(episode.get('season')), _number(episode.get('episode'))
        if show is None or season is None or not number:
            continue
        watched, at = _state(episode)
        _, _, tmdb, before, at_before, _, rating = show['episodes'].get((season, number), (0, 0, 0, 0, 0, 0, 0))
        # The last but one is TheTVDB's number, which Kodi has no need for.
        show['episodes'][season, number] = [season, number, tmdb or tmdb_of(episode), int(watched or before), max(at, at_before), 0, rating or _rating(episode)]
    return list(films.values()) + [
        {'kind': 'show', 'tmdb': tmdb, 'name': show['title'], 'watched': False, 'at': 0, 'rating': show['rating'], 'episodes': [show['episodes'][key] for key in sorted(show['episodes'])]}
        for tmdb, show in series.items()
    ]


def go_on_at(details, place):
    """
    Where to go on and how long it is, in seconds. (0, 0) when it was played
    here since, already stands about there, or nobody knows how long it is.
    """
    resume = details.get('resume') or {}
    streams = (details.get('streamdetails') or {}).get('video') or [{}]
    total = resume.get('total') or streams[0].get('duration') or details.get('runtime') or 0
    position = total * place['progress'] / 100.0
    if total <= 0 or seconds_of(details.get('lastplayed')) > place['at'] or abs((resume.get('position') or 0) - position) <= total / 50.0:
        return 0, 0
    return position, total


def parts_of(titles, titles_at_once=100, episodes_at_once=20000):
    """In parts, so a large library fits. An empty library is one empty part."""
    parts, episodes = [[]], 0
    for title in titles:
        count = len(title['episodes'] or [])
        if len(parts[-1]) == titles_at_once or (parts[-1] and episodes + count > episodes_at_once):
            parts.append([])
            episodes = 0
        parts[-1].append(title)
        episodes += count
    return parts
