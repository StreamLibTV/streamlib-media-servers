using System.ComponentModel.DataAnnotations;
using MediaBrowser.Common.Api;
using MediaBrowser.Controller;
using MediaBrowser.Controller.Library;
using Microsoft.AspNetCore.Authorization;
using Microsoft.AspNetCore.Mvc;

namespace StreamLib.Jellyfin;

/// <summary>What the settings page of the plugin asks. Only for who manages this server.</summary>
[ApiController]
[Route("StreamLib/Links")]
[Authorize(Policy = Policies.RequiresElevation)]
public class LinksController(IUserManager users, IServerApplicationHost server, StreamLibClient client) : ControllerBase
{
    public record Person(Guid Id, string Name, string State);

    public record NewLink([Required] Guid UserId, [Required, StringLength(20)] string Code);

    [HttpGet]
    public IEnumerable<Person> Get()
    {
        var links = Plugin.Instance!.Configuration.Links;
        return users.GetUsers().OrderBy(user => user.Username).Select(user =>
        {
            var link = links.FirstOrDefault(one => one.UserId == user.Id);
            return new Person(user.Id, user.Username, link is null ? "none" : link.Ended ? "ended" : "on");
        });
    }

    [HttpPost]
    public async Task<ActionResult> Post([FromBody] NewLink wanted, CancellationToken stop)
    {
        if (users.GetUserById(wanted.UserId) is not { } user)
        {
            return NotFound();
        }

        try
        {
            var address = client.Address();
            var answer = await client.LinkAsync(address, wanted.Code, server.SystemId, server.FriendlyName, user.Username, stop).ConfigureAwait(false);
            var link = new Link { UserId = user.Id, Token = answer.Token, Address = address };
            Plugin.Instance!.ChangeLinks(links => links.Where(one => one.UserId != user.Id).Append(link));
            return Ok(new { error = (string?)null });
        }
        catch (RefusedException refused)
        {
            return Ok(new { error = refused.Message });
        }
        catch (Exception error) when (error is HttpRequestException or TaskCanceledException && !stop.IsCancellationRequested)
        {
            return Ok(new { error = "StreamLib could not be reached. Try again in a moment." });
        }
    }

    [HttpDelete("{userId}")]
    public async Task<ActionResult> Delete(Guid userId, CancellationToken stop)
    {
        var link = Plugin.Instance!.Configuration.Links.FirstOrDefault(one => one.UserId == userId);
        if (link is null)
        {
            return NoContent();
        }

        Plugin.Instance.ChangeLinks(links => links.Where(one => one.UserId != userId));
        try
        {
            await client.UnlinkAsync(link, stop).ConfigureAwait(false);
        }
        catch (Exception error) when (error is HttpRequestException or LinkEndedException or RefusedException or TaskCanceledException)
        {
            // Gone here all the same. In StreamLib it can be ended under Connections.
        }

        return NoContent();
    }
}
