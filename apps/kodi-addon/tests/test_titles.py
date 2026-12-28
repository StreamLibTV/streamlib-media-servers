import os
import sys
import time
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parents[1] / 'service.streamlib'))

from resources.lib.titles import go_on_at, ids_of, is_watched, message, parts_of, seconds_of, titles_of  # noqa: E402

SHOW = {'tvshowid': 7, 'title': 'Severance', 'uniqueid': {'tmdb': '95396'}}


def episode(number, **more):
    return dict({'tvshowid': 7, 'season': 1, 'episode': number, 'playcount': 0, 'lastplayed': '', 'uniqueid': {'tmdb': str(100 + number)}}, **more)


class Messages(unittest.TestCase):
    def test_only_known_numbers_pass(self):
        unique = {'imdb': 'tt1375666', 'tmdb': '27205', 'tvdb': '0', 'trakt': '1'}
        self.assertEqual(ids_of({'uniqueid': unique}), {'imdb': 'tt1375666', 'tmdb': '27205'})
        self.assertEqual(ids_of({'uniqueid': {'imdb': '1375666', 'tmdb': 'x'}}), {})
        self.assertEqual(ids_of({}), {})

    def test_what_has_no_number_or_is_something_else_stays_in_kodi(self):
        self.assertIsNone(message('play', {'type': 'movie', 'title': 'Our holiday', 'uniqueid': {}}))
        for kind in ('song', 'channel', 'musicvideo', 'unknown', None):
            self.assertIsNone(message('play', {'type': kind, 'uniqueid': {'tmdb': '1'}}))

    def test_an_episode_that_was_watched_to_the_end(self):
        item = {'type': 'episode', 'id': 4, 'title': 'Hello', 'showtitle': 'Severance', 'season': 2, 'episode': 1, 'uniqueid': {'tvdb': '10586352'}}
        said = message('watched', item, 57.5, 60)
        self.assertEqual((said['NotificationType'], said['PlayedToCompletion']), ('PlaybackStop', True))
        self.assertEqual((said['SeasonNumber'], said['EpisodeNumber'], said['Provider_tvdb']), (2, 1, '10586352'))
        self.assertEqual((said['PlaybackPositionTicks'], said['RunTimeTicks']), (575000000, 600000000))

    def test_a_mark_by_hand_says_so(self):
        said = message('marked', {'type': 'movie', 'id': 1, 'uniqueid': {'tmdb': '1'}})
        self.assertEqual((said['NotificationType'], said['Played'], said['SaveReason']), ('UserDataSaved', True, 'TogglePlayed'))

    def test_watched_from_nine_tenths(self):
        self.assertTrue(is_watched(54, 60))
        self.assertFalse(is_watched(53, 60))
        self.assertFalse(is_watched(5, 0))


class Library(unittest.TestCase):
    def test_the_clock_of_kodi_is_the_one_on_the_wall(self):
        os.environ['TZ'] = 'Europe/Amsterdam'
        time.tzset()
        self.assertEqual(seconds_of('2026-12-28 21:00:00'), 1798488000)
        self.assertEqual(seconds_of('2026-07-01 21:00:00'), 1782932400)
        self.assertEqual((seconds_of(''), seconds_of(None), seconds_of('soon')), (0, 0, 0))

    def test_a_film_that_is_there_twice_counts_once(self):
        copies = [
            {'title': 'Dune', 'playcount': 0, 'uniqueid': {'tmdb': '438631'}},
            {'title': 'Dune', 'playcount': 2, 'uniqueid': {'tmdb': '438631'}},
            {'title': 'Our holiday', 'playcount': 1, 'uniqueid': {}},
        ]
        titles = titles_of(copies, [], [])
        self.assertEqual([(title['tmdb'], title['watched'], title['episodes']) for title in titles], [(438631, True, None)])

    def test_episodes_go_with_their_show(self):
        episodes = [episode(2), episode(1, playcount=1), episode(-1), episode(3, tvshowid=8), episode(2, playcount=1, uniqueid={})]
        (show,) = titles_of([], [SHOW, {'tvshowid': 8, 'title': 'No number', 'uniqueid': {}}], episodes)
        self.assertEqual(show['episodes'], [[1, 1, 101, 1, 0, 0, 0], [1, 2, 102, 1, 0, 0, 0]])

    def test_ratings_come_along(self):
        film = {'title': 'The Matrix', 'uniqueid': {'tmdb': '603'}}
        movie, show = titles_of([dict(film, userrating=0), dict(film, userrating=8)], [dict(SHOW, userrating=9)], [episode(1, userrating=7)])
        self.assertEqual((movie['rating'], show['rating'], show['episodes'][0][6]), (8, 9, 7))

    def test_goes_on_where_it_was_stopped_elsewhere(self):
        place = {'progress': 40, 'at': 1798431000}
        details = {'runtime': 6000, 'resume': {'position': 0, 'total': 0}}
        self.assertEqual(go_on_at(details, place), (2400, 6000))
        self.assertEqual(go_on_at(dict(details, resume={'position': 2450, 'total': 6000}), place), (0, 0))
        self.assertEqual(go_on_at(dict(details, lastplayed='2027-06-01 21:00:00'), place), (0, 0))
        self.assertEqual(go_on_at({}, place), (0, 0))

    def test_a_time_counts_only_for_what_was_watched(self):
        (show,) = titles_of([], [SHOW], [episode(1, lastplayed='2026-12-28 21:00:00')])
        self.assertEqual(show['episodes'][0][3:5], [0, 0])

    def test_a_large_library_goes_in_parts(self):
        titles = [{'episodes': [0] * 3} for _ in range(5)]
        self.assertEqual([len(part) for part in parts_of(titles, titles_at_once=2)], [2, 2, 1])
        self.assertEqual([len(part) for part in parts_of(titles, episodes_at_once=5)], [1] * 5)
        self.assertEqual(parts_of([]), [[]])


if __name__ == '__main__':
    unittest.main()
