using MediaBrowser.Common.Configuration;
using MediaBrowser.Common.Plugins;
using MediaBrowser.Controller;
using MediaBrowser.Controller.Plugins;
using MediaBrowser.Model.Plugins;
using MediaBrowser.Model.Serialization;
using Microsoft.Extensions.DependencyInjection;

namespace StreamLib.Jellyfin;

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

public class PluginConfiguration : BasePluginConfiguration
{
    // An array, because Jellyfin keeps this as XML.
    public Link[] Links { get; set; } = [];
}

public class Plugin : BasePlugin<PluginConfiguration>, IHasWebPages
{
    private readonly Lock _links = new();

    public Plugin(IApplicationPaths paths, IXmlSerializer xml)
        : base(paths, xml)
    {
        Instance = this;
    }

    public static Plugin? Instance { get; private set; }

    public override string Name => "StreamLib";

    public override Guid Id => new("5b1f3c0e-7a52-4c1d-9d0b-6f2f5f1c8a11");

    public override string Description => "Keeps what you watch here and in StreamLib in step.";

    /// <summary>Changes the links and keeps them. One at a time, so no change is lost.</summary>
    public void ChangeLinks(Func<Link[], IEnumerable<Link>> change)
    {
        lock (_links)
        {
            Configuration.Links = [.. change(Configuration.Links)];
            SaveConfiguration();
        }

        LinksChanged?.Invoke(this, EventArgs.Empty);
    }

    public event EventHandler? LinksChanged;

    public IEnumerable<PluginPageInfo> GetPages() =>
        [new PluginPageInfo { Name = Name, EmbeddedResourcePath = "StreamLib.Jellyfin.settings.html" }];
}

public class Services : IPluginServiceRegistrator
{
    public void RegisterServices(IServiceCollection services, IServerApplicationHost host)
    {
        services.AddSingleton<StreamLibClient>();
        services.AddSingleton<Library>();
        services.AddHostedService<Keeper>();
    }
}
