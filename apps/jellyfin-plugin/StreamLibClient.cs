using System.Net;
using System.Net.Http.Headers;
using System.Net.Http.Json;
using System.Text.Json;
using MediaBrowser.Common.Net;
using MediaBrowser.Controller.Configuration;

namespace StreamLib.Jellyfin;

/// <summary>StreamLib ended this link, so there is nothing left to say to it.</summary>
public class LinkEndedException : Exception;

/// <summary>StreamLib refused, with words for the person at the screen.</summary>
public class RefusedException(string message) : Exception(message);

/// <summary>A film or show here, with what this person watched of it.</summary>
/// <param name="Episodes">Season, episode, TMDB's number for the episode, 1 when watched, and when in seconds. Null for a film.</param>
public record Title(string Kind, int Tmdb, string Name, bool Watched, long At, IReadOnlyList<long[]>? Episodes);

public record Change(string Kind, int Tmdb, int? Season, int? Episode, bool Watched);

/// <summary>Where to go on, in percent, unless it was played here after <paramref name="At"/>, in seconds.</summary>
public record Place(string Kind, int Tmdb, int? Season, int? Episode, int Progress, long At);

/// <summary>Where to listen for news, and the key for this link there.</summary>
public record Relay(string Url, string Key);

/// <param name="Step">Whether both sides are kept in step, or only counted.</param>
/// <param name="Look">Whether StreamLib wants to hear of a few titles that changed.</param>
public record SyncAnswer(bool Step, bool Look, Relay? Relay, IReadOnlyList<Change> Changes, IReadOnlyList<Place>? Places);

public record LinkAnswer(string Token);

/// <summary>The only way out of this plugin to StreamLib.</summary>
public class StreamLibClient(IHttpClientFactory clients, IServerConfigurationManager server)
{
    private const string Home = "https://streamlib.tv";
    private static readonly string[] Can = ["places"];
    private static readonly JsonSerializerOptions Json = new(JsonSerializerDefaults.Web);

    /// <summary>
    /// The StreamLib this plugin was installed from: the address of our list of
    /// versions in Jellyfin, so a trial version of StreamLib needs no setting.
    /// </summary>
    public string Address()
    {
        foreach (var repository in server.Configuration.PluginRepositories ?? [])
        {
            if (repository.Enabled
                && Uri.TryCreate(repository.Url, UriKind.Absolute, out var url)
                && url.AbsolutePath == "/api/jellyfin-plugin/manifest.json"
                && (url.Scheme == Uri.UriSchemeHttps || url.IsLoopback))
            {
                return url.GetLeftPart(UriPartial.Authority) + url.Query;
            }
        }

        return Home;
    }

    public async Task<LinkAnswer> LinkAsync(string address, string code, string serverId, string serverName, string user, CancellationToken stop)
    {
        using var response = await SendAsync(HttpMethod.Post, address, "link", null, new { player = "jellyfin", code, serverId, serverName, user }, stop).ConfigureAwait(false);
        return await ReadAsync<LinkAnswer>(response, stop).ConfigureAwait(false);
    }

    public async Task UnlinkAsync(Link link, CancellationToken stop)
    {
        using var response = await SendAsync(HttpMethod.Delete, link.Address, "link", link.Token, null, stop).ConfigureAwait(false);
    }

    public async Task TellAsync(Link link, object message, CancellationToken stop)
    {
        using var response = await SendAsync(HttpMethod.Post, link.Address, "event", link.Token, message, stop).ConfigureAwait(false);
    }

    /// <param name="round">"all" for the whole library, "some" for a few titles.</param>
    public async Task<SyncAnswer> SyncAsync(Link link, IReadOnlyList<Title> titles, string round, bool first, bool last, CancellationToken stop)
    {
        using var response = await SendAsync(HttpMethod.Post, link.Address, "sync", link.Token, new { titles, round, first, last, can = Can }, stop).ConfigureAwait(false);
        return await ReadAsync<SyncAnswer>(response, stop).ConfigureAwait(false);
    }

    private static async Task<T> ReadAsync<T>(HttpResponseMessage response, CancellationToken stop) =>
        await response.Content.ReadFromJsonAsync<T>(Json, stop).ConfigureAwait(false) ?? throw new HttpRequestException("StreamLib gave an empty answer.");

    private async Task<HttpResponseMessage> SendAsync(HttpMethod method, string address, string path, string? token, object? body, CancellationToken stop)
    {
        var url = new UriBuilder(address) { Path = $"/api/player-plugin/{path}" };
        using var request = new HttpRequestMessage(method, url.Uri);
        if (token is not null)
        {
            request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", token);
        }

        if (body is not null)
        {
            request.Content = JsonContent.Create(body, options: Json);
            // Sent with its length: StreamLib refuses a body that is too long before reading it.
            await request.Content.LoadIntoBufferAsync(stop).ConfigureAwait(false);
        }

        var response = await clients.CreateClient(NamedClient.Default).SendAsync(request, stop).ConfigureAwait(false);
        if (response.IsSuccessStatusCode)
        {
            return response;
        }

        using (response)
        {
            if (response.StatusCode == HttpStatusCode.Gone)
            {
                throw new LinkEndedException();
            }

            if (response.StatusCode is HttpStatusCode.BadRequest or HttpStatusCode.TooManyRequests && response.Content.Headers.ContentType?.MediaType == "application/json")
            {
                var refused = await response.Content.ReadFromJsonAsync<JsonElement>(stop).ConfigureAwait(false);
                if (refused.TryGetProperty("error", out var error) && error.ValueKind == JsonValueKind.String)
                {
                    throw new RefusedException(error.GetString()!);
                }
            }

            throw new HttpRequestException($"StreamLib answered {(int)response.StatusCode}.");
        }
    }
}
