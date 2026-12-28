using System.ComponentModel;
using System.Text.Json;
using Emby.Web.GenericEdit;
using Emby.Web.GenericEdit.Common;
using MediaBrowser.Common;
using MediaBrowser.Common.Configuration;
using MediaBrowser.Controller;
using MediaBrowser.Controller.Library;
using MediaBrowser.Controller.Plugins;
using MediaBrowser.Model.Attributes;

namespace StreamLib.Emby;

/// <summary>One person on this server and the StreamLib account that person linked.</summary>
public class Link
{
    public Guid UserId { get; set; }

    /// <summary>Opens only this link at StreamLib. StreamLib keeps its hash.</summary>
    public string Token { get; set; } = string.Empty;

    /// <summary>The address of StreamLib when the link was made.</summary>
    public string Address { get; set; } = string.Empty;

    /// <summary>StreamLib said the link was ended there.</summary>
    public bool Ended { get; set; }
}

/// <summary>The settings page, which Emby draws from this. Only who manages the server sees it.</summary>
public class Settings : EditableOptionsBase
{
    public override string EditorTitle => "StreamLib";

    public override string EditorDescription => "In StreamLib, open Profile, Connections, Emby. It shows a code. Choose who you are on this server, fill in the code and save.";

    [DisplayName("Linked")]
    [ReadOnly(true)]
    public string Linked { get; set; } = string.Empty;

    [DisplayName("Who are you here?")]
    [SelectItemsSource(nameof(People))]
    public string Person { get; set; } = string.Empty;

    [Browsable(false)]
    public List<EditorSelectOption> People { get; set; } = [];

    [DisplayName("Code from StreamLib")]
    [Description("It works for ten minutes.")]
    public string Code { get; set; } = string.Empty;

    [DisplayName("Address of StreamLib")]
    [Description("Leave this as it is, unless StreamLib shows you another one.")]
    public string Address { get; set; } = StreamLibClient.Home;
}

public class Plugin : BasePluginSimpleUI<Settings>
{
    private readonly object _changing = new();
    private readonly IUserManager _users;
    private readonly IServerApplicationHost _server;
    private readonly string _file;
    private Link[] _links;

    public Plugin(IApplicationHost host, IApplicationPaths paths, IUserManager users, IServerApplicationHost server)
        : base(host)
    {
        (_users, _server) = (users, server);
        // Apart from the settings, which Emby hands to the page as they are.
        _file = Path.Combine(paths.PluginConfigurationsPath, "StreamLib.links.json");
        _links = File.Exists(_file) ? JsonSerializer.Deserialize<Link[]>(File.ReadAllText(_file)) ?? [] : [];
        Instance = this;
    }

    public static Plugin? Instance { get; private set; }

    public override string Name => "StreamLib";

    public override Guid Id => new("8d0b6a7e-3c1f-4d5e-9a42-1be07c5f2d36");

    public override string Description => "Keeps what you watch here and in StreamLib in step.";

    public StreamLibClient Client { get; } = new();

    public IReadOnlyList<Link> Links => _links;

    public event EventHandler? LinksChanged;

    /// <summary>Changes the links and keeps them. One at a time, so no change is lost.</summary>
    public void ChangeLinks(Func<Link[], IEnumerable<Link>> change)
    {
        lock (_changing)
        {
            Link[] links = [.. change(_links)];
            Directory.CreateDirectory(Path.GetDirectoryName(_file)!);
            File.WriteAllText(_file + ".new", JsonSerializer.Serialize(links));
            File.Move(_file + ".new", _file, overwrite: true);
            _links = links;
        }

        LinksChanged?.Invoke(this, EventArgs.Empty);
    }

    protected override Settings OnBeforeShowUI(Settings options)
    {
        var people = _users.GetUserList(new()).OrderBy(user => user.Name).ToArray();
        options.People = [.. people.Select(user => new EditorSelectOption { Name = user.Name, Value = user.Id.ToString("N"), IsEnabled = true })];
        if (people.All(user => user.Id.ToString("N") != options.Person))
        {
            options.Person = people.FirstOrDefault()?.Id.ToString("N") ?? string.Empty;
        }

        var linked = people.Where(user => _links.Any(link => link.UserId == user.Id && !link.Ended)).Select(user => user.Name).ToArray();
        options.Linked = linked.Length > 0 ? $"{string.Join(", ", linked)}. End a link in StreamLib, under Connections." : "Nobody yet.";
        options.Code = string.Empty;
        return options;
    }

    protected override bool OnOptionsSaving(Settings options)
    {
        var code = options.Code?.Trim() ?? string.Empty;
        options.Code = string.Empty;
        options.People = [];
        // An exception is what Emby shows to the person.
        if (code.Length > 0)
        {
            LinkPerson(options, code);
        }

        return true;
    }

    private void LinkPerson(Settings options, string code)
    {
        if (!Guid.TryParse(options.Person, out var id) || _users.GetUserById(id) is not { } user)
        {
            throw new ArgumentException("Choose who you are on this server.");
        }

        if (!Uri.TryCreate(options.Address?.Trim(), UriKind.Absolute, out var url) || !(url.Scheme == Uri.UriSchemeHttps || (url.IsLoopback && url.Scheme == Uri.UriSchemeHttp)))
        {
            throw new ArgumentException($"The address of StreamLib is {StreamLibClient.Home}.");
        }

        var address = url.GetLeftPart(UriPartial.Authority) + url.Query;
        string token;
        try
        {
            token = Task.Run(async () =>
            {
                using var patience = new CancellationTokenSource(TimeSpan.FromSeconds(20));
                return await Client.LinkAsync(address, code, _server.SystemId, _server.FriendlyName, user.Name, patience.Token).ConfigureAwait(false);
            }).GetAwaiter().GetResult().Token;
        }
        catch (Exception error) when (error is HttpRequestException or OperationCanceledException or JsonException)
        {
            throw new InvalidOperationException("StreamLib could not be reached. Try again in a moment.", error);
        }

        ChangeLinks(links => links.Where(one => one.UserId != user.Id).Append(new Link { UserId = user.Id, Token = token, Address = address }));
    }
}
