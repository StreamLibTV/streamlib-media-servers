using System.Globalization;
using MediaBrowser.Controller.Entities;
using MediaBrowser.Controller.Entities.Movies;
using MediaBrowser.Controller.Entities.TV;
using MediaBrowser.Controller.Library;
using MediaBrowser.Model.Entities;

namespace StreamLib.Emby;

/// <summary>What StreamLib and Emby both call a title: "movie" or "show" and its number at TMDB.</summary>
public record TitleKey(string Kind, int Tmdb);

/// <summary>
/// Reads what someone may see on this server and marks it watched or not, or
/// sets where they stopped. That is all the plugin can do here: no addresses, no files, nobody else.
/// </summary>
public class Library(ILibraryManager library, IUserDataManager userData)
{
    /// <summary>Everything this person can see, or only these titles.</summary>
    public IReadOnlyList<Title> Read(User user, IReadOnlySet<TitleKey>? only, CancellationToken stop)
    {
        var titles = new List<Title>();
        foreach (var movies in Find(user, nameof(Movie), "movie", only).GroupBy(KeyOf))
        {
            stop.ThrowIfCancellationRequested();
            if (movies.Key is not { } key)
            {
                continue;
            }

            var seen = movies.Select(movie => Seen(user, movie)).ToArray();
            titles.Add(new Title(key.Kind, key.Tmdb, movies.First().Name ?? string.Empty, seen.Any(one => one.Watched), seen.Max(one => one.At), null));
        }

        foreach (var shows in Find(user, nameof(Series), "show", only).GroupBy(KeyOf))
        {
            stop.ThrowIfCancellationRequested();
            if (shows.Key is not { } key)
            {
                continue;
            }

            var episodes = shows.SelectMany(show => Episodes(user, (Series)show))
                .GroupBy(episode => (Season: episode.ParentIndexNumber!.Value, Episode: episode.IndexNumber!.Value))
                .Select(copies =>
                {
                    var seen = copies.Select(copy => Seen(user, copy)).ToArray();
                    var tmdb = copies.Select(TmdbOf).FirstOrDefault(id => id > 0);
                    // Emby asks TheTVDB about episodes, unless someone chose otherwise, and then has no number of TMDB.
                    var tvdb = copies.Select(TvdbOf).FirstOrDefault(id => id > 0);
                    return new long[] { copies.Key.Season, copies.Key.Episode, tmdb, seen.Any(one => one.Watched) ? 1 : 0, seen.Max(one => one.At), tvdb };
                })
                .ToArray();
            if (episodes.Length > 0)
            {
                titles.Add(new Title(key.Kind, key.Tmdb, shows.First().Name ?? string.Empty, false, 0, episodes));
            }
        }

        return titles;
    }

    /// <summary>Marks every copy of these. Answers the titles that were touched.</summary>
    public IReadOnlySet<TitleKey> Apply(User user, IReadOnlyList<Change> changes, CancellationToken stop)
    {
        var touched = new HashSet<TitleKey>();
        foreach (var title in changes.GroupBy(change => new TitleKey(change.Kind, change.Tmdb)))
        {
            var copies = Copies(user, title.Key);
            foreach (var change in title)
            {
                foreach (var item in copies(change.Season, change.Episode))
                {
                    stop.ThrowIfCancellationRequested();
                    Mark(user, item, change.Watched);
                    touched.Add(title.Key);
                }
            }
        }

        return touched;
    }

    /// <summary>Sets where this person stopped on another player, unless it was played here since or already stands about there.</summary>
    public void GoOn(User user, IReadOnlyList<Place> places, CancellationToken stop)
    {
        foreach (var place in places)
        {
            foreach (var item in Copies(user, new TitleKey(place.Kind, place.Tmdb))(place.Season, place.Episode))
            {
                stop.ThrowIfCancellationRequested();
                var data = userData.GetUserData(user, item);
                if (data is null || item.RunTimeTicks is null or <= 0 || (data.LastPlayedDate is { } played && played.ToUnixTimeSeconds() > place.At))
                {
                    continue;
                }

                var length = item.RunTimeTicks!.Value;
                var position = length / 100 * Math.Clamp(place.Progress, 0, 100);
                if (Math.Abs(data.PlaybackPositionTicks - position) <= length / 50)
                {
                    continue;
                }

                data.PlaybackPositionTicks = position;
                data.LastPlayedDate = DateTimeOffset.FromUnixTimeSeconds(place.At);
                userData.SaveUserData(user, item, data, UserDataSaveReason.Import, CancellationToken.None);
            }
        }
    }

    /// <summary>Every copy of a film, or of one episode of a show.</summary>
    private Func<int?, int?, IEnumerable<BaseItem>> Copies(User user, TitleKey title)
    {
        var isMovie = title.Kind == "movie";
        var found = Find(user, isMovie ? nameof(Movie) : nameof(Series), title.Kind, new HashSet<TitleKey> { title });
        var episodes = isMovie ? [] : found.SelectMany(show => Episodes(user, (Series)show)).ToArray();
        return (season, number) => isMovie ? found : episodes.Where(episode => episode.ParentIndexNumber == season && episode.IndexNumber == number);
    }

    /// <summary>What this is by now. Its number at TMDB only comes some time after the file.</summary>
    public TitleKey? KeyOf(Guid id) => library.GetItemById(id) is { IsVirtualItem: false } item ? KeyOf(item) : null;

    public static TitleKey? KeyOf(BaseItem item)
    {
        var (kind, of) = item switch
        {
            Movie => ("movie", item),
            // A show in another order counts its seasons in another way than TMDB does.
            Series { DisplayOrder: SeriesDisplayOrder.Aired } => ("show", item),
            Episode { Series: { } show } => ("show", show),
            _ => (string.Empty, item),
        };
        return kind.Length > 0 && TmdbOf(of) is > 0 and var tmdb ? new TitleKey(kind, tmdb) : null;
    }

    private static int TmdbOf(BaseItem item) => NumberOf(item, MetadataProviders.Tmdb);

    private static int TvdbOf(BaseItem item) => NumberOf(item, MetadataProviders.Tvdb);

    private static int NumberOf(BaseItem item, MetadataProviders where) =>
        int.TryParse(item.GetProviderId(where), NumberStyles.None, CultureInfo.InvariantCulture, out var id) ? id : 0;

    private IReadOnlyList<BaseItem> Find(User user, string type, string kind, IReadOnlySet<TitleKey>? only)
    {
        var ids = only?.Where(title => title.Kind == kind).Select(title => title.Tmdb.ToString(CultureInfo.InvariantCulture)).ToArray();
        if (ids is { Length: 0 })
        {
            return [];
        }

        var query = new InternalItemsQuery(user) { IncludeItemTypes = [type], Recursive = true, IsVirtualItem = false };
        return [.. library.GetItemList(query).Where(item => ids is null || ids.Contains(item.GetProviderId(MetadataProviders.Tmdb)))];
    }

    private IEnumerable<BaseItem> Episodes(User user, Series show)
    {
        var query = new InternalItemsQuery(user) { IncludeItemTypes = [nameof(Episode)], AncestorIds = [show.InternalId], Recursive = true, IsVirtualItem = false };
        return library.GetItemList(query).Where(episode => episode.ParentIndexNumber is >= 0 && episode.IndexNumber is >= 1);
    }

    private (bool Watched, long At) Seen(User user, BaseItem item)
    {
        var data = userData.GetUserData(user, item);
        return data is { Played: true }
            ? (true, data.LastPlayedDate is { } at ? at.ToUnixTimeSeconds() : 0)
            : (false, 0);
    }

    private void Mark(User user, BaseItem item, bool watched)
    {
        var data = userData.GetUserData(user, item);
        if (data is null || data.Played == watched)
        {
            return;
        }

        data.Played = watched;
        data.PlayCount = watched ? Math.Max(1, data.PlayCount) : 0;
        data.PlaybackPositionTicks = 0;
        data.LastPlayedDate = watched ? data.LastPlayedDate ?? DateTimeOffset.UtcNow : null;
        // Import, and not the reason of a tap: that is how this plugin knows its own marks.
        userData.SaveUserData(user, item, data, UserDataSaveReason.Import, CancellationToken.None);
    }
}
