using System.Collections.Concurrent;
using MediaBrowser.Controller.Entities;
using MediaBrowser.Controller.Entities.Movies;
using MediaBrowser.Controller.Entities.TV;
using MediaBrowser.Controller.Library;
using MediaBrowser.Controller.Plugins;
using MediaBrowser.Controller.Session;
using MediaBrowser.Model.Logging;
using MediaBrowser.Model.Entities;

namespace StreamLib.Emby;

/// <summary>Watches what happens on this server and gives it to the link of the person it is about.</summary>
public class Keeper(ISessionManager sessions, IUserDataManager userData, IUserManager users, ILibraryManager items, ILogManager logs) : IServerEntryPoint
{
    private readonly Dictionary<string, LinkKeeper> _running = [];
    private readonly object _changing = new();
    private readonly Library _library = new(items, userData);

    /// <summary>What each session was doing, so only a change is told: progress comes every few seconds.</summary>
    private readonly ConcurrentDictionary<string, bool> _paused = new();

    /// <summary>What came into the library, and the wait until that is done.</summary>
    private static readonly TimeSpan AfterAdding = TimeSpan.FromMinutes(1);
    private readonly ConcurrentDictionary<Guid, bool> _added = new();
    private Timer _quiet = null!;

    public void Run()
    {
        _quiet = new Timer(_ => TellAdded());
        sessions.PlaybackStart += OnStart;
        sessions.PlaybackProgress += OnProgress;
        sessions.PlaybackStopped += OnStopped;
        userData.UserDataSaved += OnSaved;
        items.ItemAdded += OnAdded;
        Plugin.Instance!.LinksChanged += OnLinksChanged;
        Match();
    }

    public void Dispose()
    {
        sessions.PlaybackStart -= OnStart;
        sessions.PlaybackProgress -= OnProgress;
        sessions.PlaybackStopped -= OnStopped;
        userData.UserDataSaved -= OnSaved;
        items.ItemAdded -= OnAdded;
        _quiet?.Dispose();
        Plugin.Instance!.LinksChanged -= OnLinksChanged;
        lock (_changing)
        {
            foreach (var one in _running.Values)
            {
                _ = one.StopAsync();
            }

            _running.Clear();
        }

        GC.SuppressFinalize(this);
    }

    private void OnLinksChanged(object? sender, EventArgs e) => Match();

    /// <summary>One keeper for each link that is on.</summary>
    private void Match()
    {
        lock (_changing)
        {
            var links = Plugin.Instance!.Links.Where(link => !link.Ended).ToDictionary(link => link.Token);
            foreach (var gone in _running.Keys.Except(links.Keys).ToArray())
            {
                _ = _running[gone].StopAsync();
                _running.Remove(gone);
            }

            foreach (var (token, link) in links)
            {
                if (!_running.ContainsKey(token))
                {
                    _running[token] = new LinkKeeper(link, users, _library, Plugin.Instance.Client, logs.GetLogger("StreamLib"));
                }
            }
        }
    }

    private LinkKeeper? Of(Guid user)
    {
        lock (_changing)
        {
            return _running.Values.FirstOrDefault(one => one.UserId == user);
        }
    }

    private void OnStart(object? sender, PlaybackProgressEventArgs e) => Playing("PlaybackStart", e, false);

    private void OnProgress(object? sender, PlaybackProgressEventArgs e)
    {
        // Only one that was seen to start. A stop took it out, so a late message is no new start.
        if (_paused.TryGetValue(PlayOf(e), out var was) && was != e.IsPaused)
        {
            Playing("PlaybackProgress", e, false);
        }
    }

    private void OnStopped(object? sender, PlaybackStopEventArgs e) => Playing("PlaybackStop", e, e.PlayedToCompletion);

    private static string PlayOf(PlaybackProgressEventArgs e) => $"{e.Session?.Id}:{e.Item?.Id}";

    private void Playing(string type, PlaybackProgressEventArgs e, bool toTheEnd)
    {
        if (type == "PlaybackStop")
        {
            _paused.TryRemove(PlayOf(e), out _);
        }

        if (e.Item is not (Movie or Episode))
        {
            return;
        }

        var told = false;
        foreach (var user in e.Users)
        {
            if (Of(user.Id) is not { } keeper)
            {
                continue;
            }

            told = true;
            keeper.Tell(Message(type, e.Item, e.PlaybackPositionTicks, e.IsPaused, toTheEnd, null));
            if (toTheEnd)
            {
                keeper.Look(Library.KeyOf(e.Item));
            }
        }

        if (told && type != "PlaybackStop")
        {
            _paused[PlayOf(e)] = e.IsPaused;
        }
    }

    private void OnAdded(object? sender, ItemChangeEventArgs e)
    {
        if (e.Item is Movie or Episode)
        {
            _added[e.Item.Id] = true;
            _quiet.Change(AfterAdding, Timeout.InfiniteTimeSpan);
        }
    }

    /// <summary>Nothing came in for a while, so what did has its numbers by now.</summary>
    private void TellAdded()
    {
        var keys = new HashSet<TitleKey>();
        foreach (var id in _added.Keys)
        {
            _added.TryRemove(id, out _);
            if (_library.KeyOf(id) is { } key)
            {
                keys.Add(key);
            }
        }

        lock (_changing)
        {
            foreach (var keeper in keys.Count > 0 ? _running.Values.ToArray() : [])
            {
                keeper.Added(keys);
            }
        }
    }

    private void OnSaved(object? sender, UserDataSaveEventArgs e)
    {
        // Only a tap on watched or not watched. This plugin marks for another reason, so it never hears itself.
        if (e.SaveReason != UserDataSaveReason.TogglePlayed || e.Item is not (Movie or Episode) || Of(e.User.Id) is not { } keeper)
        {
            return;
        }

        var key = Library.KeyOf(e.Item);
        if (e.UserData.Played && !(keeper.InStep && key is not null))
        {
            keeper.Tell(Message("UserDataSaved", e.Item, null, false, false, "TogglePlayed"));
        }

        keeper.Look(key);
    }

    /// <summary>In the words of Jellyfin, so StreamLib reads both alike.</summary>
    private static object Message(string type, BaseItem item, long? position, bool paused, bool toTheEnd, string? reason)
    {
        var episode = item as Episode;
        var tvdb = item.GetProviderId(MetadataProviders.Tvdb);
        return new Dictionary<string, object?>
        {
            ["NotificationType"] = type,
            ["ItemType"] = episode is null ? "Movie" : "Episode",
            ["ItemId"] = item.Id.ToString("N"),
            ["Name"] = item.Name,
            ["SeriesName"] = episode?.SeriesName,
            ["SeasonNumber"] = episode?.ParentIndexNumber,
            ["EpisodeNumber"] = episode?.IndexNumber,
            ["RunTimeTicks"] = item.RunTimeTicks,
            ["PlaybackPositionTicks"] = position,
            ["IsPaused"] = paused,
            ["PlayedToCompletion"] = toTheEnd,
            ["Played"] = reason is not null,
            ["SaveReason"] = reason,
            // TheTVDB sometimes has the IMDb number of the episode next to it, and Emby takes that over.
            ["Provider_imdb"] = episode is not null && tvdb is not null ? null : item.GetProviderId(MetadataProviders.Imdb),
            ["Provider_tmdb"] = item.GetProviderId(MetadataProviders.Tmdb),
            ["Provider_tvdb"] = tvdb,
        };
    }
}
