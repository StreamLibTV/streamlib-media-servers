using System.Collections.Concurrent;
using MediaBrowser.Controller.Entities;
using MediaBrowser.Controller.Entities.Movies;
using MediaBrowser.Controller.Entities.TV;
using MediaBrowser.Controller.Library;
using MediaBrowser.Controller.Session;
using MediaBrowser.Model.Entities;
using Microsoft.Extensions.Hosting;
using Microsoft.Extensions.Logging;

namespace StreamLib.Jellyfin;

/// <summary>Watches what happens on this server and gives it to the link of the person it is about.</summary>
public class Keeper(ISessionManager sessions, IUserDataManager userData, IUserManager users, ILibraryManager items, Library library, StreamLibClient client, ILoggerFactory logs) : IHostedService
{
    private readonly Dictionary<string, LinkKeeper> _running = [];
    private readonly Lock _changing = new();

    /// <summary>What each session was doing, so only a change is told: progress comes every few seconds.</summary>
    private readonly ConcurrentDictionary<string, bool> _paused = new();

    /// <summary>What came into the library, and the wait until that is done.</summary>
    private static readonly TimeSpan AfterAdding = TimeSpan.FromMinutes(1);
    private readonly ConcurrentDictionary<Guid, bool> _added = new();
    private Timer _quiet = null!;

    public Task StartAsync(CancellationToken cancellationToken)
    {
        _quiet = new Timer(_ => TellAdded());
        sessions.PlaybackStart += OnStart;
        sessions.PlaybackProgress += OnProgress;
        sessions.PlaybackStopped += OnStopped;
        userData.UserDataSaved += OnSaved;
        items.ItemAdded += OnAdded;
        Plugin.Instance!.LinksChanged += OnLinksChanged;
        Match();
        return Task.CompletedTask;
    }

    public async Task StopAsync(CancellationToken cancellationToken)
    {
        sessions.PlaybackStart -= OnStart;
        sessions.PlaybackProgress -= OnProgress;
        sessions.PlaybackStopped -= OnStopped;
        userData.UserDataSaved -= OnSaved;
        items.ItemAdded -= OnAdded;
        _quiet.Dispose();
        Plugin.Instance!.LinksChanged -= OnLinksChanged;
        LinkKeeper[] all;
        lock (_changing)
        {
            all = [.. _running.Values];
            _running.Clear();
        }

        await Task.WhenAll(all.Select(one => one.StopAsync())).ConfigureAwait(false);
    }

    private void OnLinksChanged(object? sender, EventArgs e) => Match();

    /// <summary>One keeper for each link that is on.</summary>
    private void Match()
    {
        lock (_changing)
        {
            var links = Plugin.Instance!.Configuration.Links.Where(link => !link.Ended).ToDictionary(link => link.Token);
            foreach (var gone in _running.Keys.Except(links.Keys).ToArray())
            {
                _ = _running[gone].StopAsync();
                _running.Remove(gone);
            }

            foreach (var (token, link) in links)
            {
                if (!_running.ContainsKey(token))
                {
                    _running[token] = new LinkKeeper(link, users, library, client, logs.CreateLogger<LinkKeeper>());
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

        if (e.Item is not (Movie or Episode) || e.Item.IsThemeMedia)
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
            if (library.KeyOf(id) is { } key)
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
        if (e.SaveReason != UserDataSaveReason.TogglePlayed || e.Item is not (Movie or Episode) || Of(e.UserId) is not { } keeper)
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

    /// <summary>In the same words as the Webhook plugin, so StreamLib reads both alike.</summary>
    private static object Message(string type, BaseItem item, long? position, bool paused, bool toTheEnd, string? reason)
    {
        var episode = item as Episode;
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
            ["Provider_imdb"] = item.GetProviderId(MetadataProvider.Imdb),
            ["Provider_tmdb"] = item.GetProviderId(MetadataProvider.Tmdb),
            ["Provider_tvdb"] = item.GetProviderId(MetadataProvider.Tvdb),
        };
    }
}
