using System.Net;
using System.Net.Http.Headers;
using System.Net.Sockets;
using System.Net.WebSockets;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json;
using System.Threading.Channels;
using MediaBrowser.Controller.Library;
using MediaBrowser.Model.Logging;

namespace StreamLib.Emby;

/// <summary>
/// Keeps one person's link going. Two loops: one tells StreamLib what happened
/// here, in order, and compares titles; the other listens at the relay. The
/// relay only says which titles to look at. What to do with them comes from
/// StreamLib itself, over this link.
/// </summary>
public sealed class LinkKeeper
{
    private const int TitlesAtOnce = 100;
    private const int EpisodesAtOnce = 20_000;
    private static readonly TimeSpan Quiet = TimeSpan.FromSeconds(1);
    private static readonly TimeSpan LongestWait = TimeSpan.FromSeconds(20);
    private static readonly TimeSpan LongAway = TimeSpan.FromMinutes(2);
    private static readonly JsonSerializerOptions Json = new(JsonSerializerDefaults.Web);
    private static readonly HttpMessageInvoker Wire = new(new SocketsHttpHandler { ConnectCallback = ConnectAsync });

    private readonly Link _link;
    private readonly IUserManager _users;
    private readonly Library _library;
    private readonly StreamLibClient _client;
    private readonly ILogger _log;
    private readonly CancellationTokenSource _stopping = new();
    private readonly Channel<Work> _work = Channel.CreateBounded<Work>(new BoundedChannelOptions(5_000) { FullMode = BoundedChannelFullMode.DropOldest, SingleReader = true });
    private readonly TaskCompletionSource<Relay> _relay = new(TaskCreationOptions.RunContinuationsAsynchronously);
    private readonly Task _all;
    private volatile bool _inStep;
    private volatile bool _looks;

    public LinkKeeper(Link link, IUserManager users, Library library, StreamLibClient client, ILogger log)
    {
        (_link, _users, _library, _client, _log) = (link, users, library, client, log);
        LookAtAll();
        _all = Task.WhenAll(Task.Run(WorkAsync), Task.Run(ListenAsync), Task.Run(EveryDayAsync));
    }

    public Guid UserId => _link.UserId;

    /// <summary>Whether StreamLib said to keep both sides in step.</summary>
    public bool InStep => _inStep;

    /// <summary>Something to tell, a title to compare, or with neither the whole library.</summary>
    private sealed record Work(object? Message, TitleKey? Title);

    public void Tell(object message) => _work.Writer.TryWrite(new Work(message, null));

    public void Look(TitleKey? title)
    {
        if (title is not null && _looks)
        {
            _work.Writer.TryWrite(new Work(null, title));
        }
    }

    /// <summary>These came into the library. Many at once is a round of everything.</summary>
    public void Added(IReadOnlyCollection<TitleKey> titles)
    {
        if (titles.Count > TitlesAtOnce)
        {
            LookAtAll();
            return;
        }

        foreach (var title in titles)
        {
            _work.Writer.TryWrite(new Work(null, title));
        }
    }

    public async Task StopAsync()
    {
        _stopping.Cancel();
        try
        {
            await _all.ConfigureAwait(false);
        }
        catch (Exception)
        {
            // It ends, however it does.
        }
    }

    private void LookAtAll() => _work.Writer.TryWrite(new Work(null, null));

    private async Task WorkAsync()
    {
        var stop = _stopping.Token;
        var titles = new HashSet<TitleKey>();
        var all = false;
        var since = DateTime.MaxValue;
        try
        {
            while (true)
            {
                // Titles wait for a quiet moment, so marking a season is one question.
                var waiting = all || titles.Count > 0;
                if (waiting && (DateTime.UtcNow - since > LongestWait || !await NextWithinAsync(Quiet, stop).ConfigureAwait(false)))
                {
                    var which = all ? null : titles;
                    await TryAsync(() => CompareAsync(which, stop), stop).ConfigureAwait(false);
                    (titles, all, since) = ([], false, DateTime.MaxValue);
                    continue;
                }

                var work = await _work.Reader.ReadAsync(stop).ConfigureAwait(false);
                if (work.Message is { } message)
                {
                    await TryAsync(() => _client.TellAsync(_link, message, stop), stop).ConfigureAwait(false);
                    continue;
                }

                if (!waiting)
                {
                    since = DateTime.UtcNow;
                }

                if (work.Title is { } title)
                {
                    titles.Add(title);
                }
                else
                {
                    all = true;
                }
            }
        }
        catch (OperationCanceledException)
        {
            // The link or the server stops.
        }
        catch (LinkEndedException)
        {
            _log.Info("StreamLib ended the link of this person.");
            Plugin.Instance!.ChangeLinks(links => links.Select(link =>
            {
                link.Ended |= link.Token == _link.Token;
                return link;
            }));
        }
    }

    private async Task<bool> NextWithinAsync(TimeSpan time, CancellationToken stop)
    {
        using var patience = CancellationTokenSource.CreateLinkedTokenSource(stop);
        patience.CancelAfter(time);
        try
        {
            return await _work.Reader.WaitToReadAsync(patience.Token).ConfigureAwait(false);
        }
        catch (OperationCanceledException) when (!stop.IsCancellationRequested)
        {
            return false;
        }
    }

    /// <summary>Three tries. What still fails is found again when the whole library is compared.</summary>
    private async Task TryAsync(Func<Task> work, CancellationToken stop)
    {
        for (var attempt = 1; ; attempt++)
        {
            try
            {
                await work().ConfigureAwait(false);
                return;
            }
            catch (Exception error) when (error is not LinkEndedException && !stop.IsCancellationRequested)
            {
                if (attempt == 3 || error is RefusedException)
                {
                    _log.Warn($"StreamLib could not be told: {error.Message}");
                    return;
                }

                await Task.Delay(TimeSpan.FromSeconds(attempt * 5), stop).ConfigureAwait(false);
            }
        }
    }

    private async Task CompareAsync(HashSet<TitleKey>? only, CancellationToken stop)
    {
        if (_users.GetUserById(UserId) is not { } user)
        {
            return;
        }

        var touched = new HashSet<TitleKey>();
        var parts = Parts(_library.Read(user, only, stop)).ToArray();
        for (var part = 0; part < parts.Length; part++)
        {
            var answer = await _client.SyncAsync(_link, parts[part], only is null ? "all" : "some", part == 0, part == parts.Length - 1, stop).ConfigureAwait(false);
            (_inStep, _looks) = (answer.Step, answer.Look);
            if (answer.Relay is not null)
            {
                _relay.TrySetResult(answer.Relay);
            }

            touched.UnionWith(_library.Apply(user, answer.Changes, stop));
            _library.GoOn(user, answer.Places ?? [], stop);
        }

        // Tell how it stands now, so StreamLib knows what arrived.
        foreach (var part in touched.Count > 0 ? Parts(_library.Read(user, touched, stop)) : [])
        {
            await _client.SyncAsync(_link, part, "some", false, false, stop).ConfigureAwait(false);
        }
    }

    /// <summary>In parts, so a large library fits. An empty library is one empty part.</summary>
    private static IEnumerable<IReadOnlyList<Title>> Parts(IReadOnlyList<Title> titles)
    {
        var part = new List<Title>();
        var episodes = 0;
        foreach (var title in titles)
        {
            if (part.Count == TitlesAtOnce || (part.Count > 0 && episodes + (title.Episodes?.Count ?? 0) > EpisodesAtOnce))
            {
                yield return part;
                (part, episodes) = ([], 0);
            }

            part.Add(title);
            episodes += title.Episodes?.Count ?? 0;
        }

        yield return part;
    }

    private async Task EveryDayAsync()
    {
        using var timer = new PeriodicTimer(TimeSpan.FromHours(24));
        while (await timer.WaitForNextTickAsync(_stopping.Token).ConfigureAwait(false))
        {
            LookAtAll();
        }
    }

    private async Task ListenAsync()
    {
        var stop = _stopping.Token;
        var relay = await _relay.Task.WaitAsync(stop).ConfigureAwait(false);
        var failures = 0;
        DateTime? away = null;
        while (!stop.IsCancellationRequested)
        {
            try
            {
                using var socket = await OpenAsync(relay, stop).ConfigureAwait(false);
                if (DateTime.UtcNow - away > LongAway)
                {
                    LookAtAll();
                }

                (failures, away) = (0, null);
                _log.Info("Listening for news from StreamLib.");
                await HearAsync(socket, stop).ConfigureAwait(false);
            }
            catch (Exception error) when (!stop.IsCancellationRequested)
            {
                _log.Debug($"The relay is away: {error.Message}");
            }

            away ??= DateTime.UtcNow;
            var pause = Math.Min(300, 2 << Math.Min(failures++, 8)) * (0.75 + (Random.Shared.NextDouble() / 2));
            await Task.Delay(TimeSpan.FromSeconds(pause), stop).ConfigureAwait(false);
        }
    }

    /// <summary>
    /// A WebSocket of .NET 6 or 8 never finds out that the other side is gone, and
    /// that of .NET 6 takes no connection of ours. So this asks for one by hand.
    /// </summary>
    private static async Task<WebSocket> OpenAsync(Relay relay, CancellationToken stop)
    {
        using var patience = CancellationTokenSource.CreateLinkedTokenSource(stop);
        patience.CancelAfter(TimeSpan.FromSeconds(20));
        var url = new UriBuilder(relay.Url);
        url.Scheme = url.Scheme == "ws" ? Uri.UriSchemeHttp : Uri.UriSchemeHttps;
        var key = Convert.ToBase64String(RandomNumberGenerator.GetBytes(16));
        using var request = new HttpRequestMessage(HttpMethod.Get, url.Uri);
        request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", relay.Key);
        request.Headers.Connection.Add("Upgrade");
        request.Headers.Upgrade.Add(new ProductHeaderValue("websocket"));
        request.Headers.Add("Sec-WebSocket-Version", "13");
        request.Headers.Add("Sec-WebSocket-Key", key);

        var response = await Wire.SendAsync(request, patience.Token).ConfigureAwait(false);
        var accept = Convert.ToBase64String(SHA1.HashData(Encoding.ASCII.GetBytes(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11")));
        if (response.StatusCode != HttpStatusCode.SwitchingProtocols || !response.Headers.TryGetValues("Sec-WebSocket-Accept", out var answers) || answers.FirstOrDefault() != accept)
        {
            response.Dispose();
            throw new HttpRequestException($"The relay answered {(int)response.StatusCode}.");
        }

        // The pongs are heard by Cloudflare itself, without waking anything of ours.
        return WebSocket.CreateFromStream(await response.Content.ReadAsStreamAsync(patience.Token).ConfigureAwait(false), isServer: false, subProtocol: null, TimeSpan.FromSeconds(50));
    }

    /// <summary>The system asks whether the other side is there: without it the connection fails after a minute and a bit.</summary>
    private static async ValueTask<Stream> ConnectAsync(SocketsHttpConnectionContext context, CancellationToken stop)
    {
        var socket = new Socket(SocketType.Stream, ProtocolType.Tcp) { NoDelay = true };
        try
        {
            // Options only after connecting: outside Windows a socket that has them cannot try several addresses.
            await socket.ConnectAsync(context.DnsEndPoint, stop).ConfigureAwait(false);
            socket.SetSocketOption(SocketOptionLevel.Socket, SocketOptionName.KeepAlive, true);
            socket.SetSocketOption(SocketOptionLevel.Tcp, SocketOptionName.TcpKeepAliveTime, 50);
            socket.SetSocketOption(SocketOptionLevel.Tcp, SocketOptionName.TcpKeepAliveInterval, 10);
            socket.SetSocketOption(SocketOptionLevel.Tcp, SocketOptionName.TcpKeepAliveRetryCount, 3);
            return new NetworkStream(socket, ownsSocket: true);
        }
        catch
        {
            socket.Dispose();
            throw;
        }
    }

    private async Task HearAsync(WebSocket socket, CancellationToken stop)
    {
        var buffer = new byte[4096];
        while (true)
        {
            var length = 0;
            WebSocketReceiveResult part;
            do
            {
                part = await socket.ReceiveAsync(new ArraySegment<byte>(buffer, length, buffer.Length - length), stop).ConfigureAwait(false);
                length += part.Count;
            }
            while (!part.EndOfMessage && length < buffer.Length);

            if (part.MessageType == WebSocketMessageType.Close || !part.EndOfMessage)
            {
                return;
            }

            Hear(buffer.AsSpan(0, length));
        }
    }

    private sealed record News(TitleKey[]? Titles);

    /// <summary>These titles, or without any the whole library.</summary>
    private void Hear(ReadOnlySpan<byte> text)
    {
        try
        {
            if (JsonSerializer.Deserialize<News>(text, Json)?.Titles is { Length: > 0 and <= 20 } titles)
            {
                foreach (var title in titles)
                {
                    _work.Writer.TryWrite(new Work(null, title));
                }
            }
            else
            {
                LookAtAll();
            }
        }
        catch (JsonException)
        {
            // Not from StreamLib.
        }
    }
}
