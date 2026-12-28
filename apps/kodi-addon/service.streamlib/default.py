"""What opens when someone chooses StreamLib among the add-ons: link it, or end the link."""

import xbmc
import xbmcgui

from resources.lib import link


def words(number):
    return link.ADDON.getLocalizedString(number)


def attempt(work, done):
    try:
        work()
    except link.Refused as error:
        return xbmcgui.Dialog().ok('StreamLib', str(error))
    except Exception as error:  # No network, or StreamLib is away.
        xbmc.log('StreamLib: %s' % error, xbmc.LOGWARNING)
        return xbmcgui.Dialog().ok('StreamLib', words(32005))
    finally:
        xbmc.executebuiltin('NotifyAll(%s,link_changed)' % link.ADDON.getAddonInfo('id'))
    return xbmcgui.Dialog().ok('StreamLib', words(done))


if __name__ == '__main__':
    if link.token():
        if xbmcgui.Dialog().yesno('StreamLib', words(32002), yeslabel=words(32003)):
            attempt(link.disconnect, 32004)
    else:
        code = xbmcgui.Dialog().input(words(32000)).strip()
        if '://' in code:  # A trial version of StreamLib shows its address to paste first.
            link.ADDON.setSetting('address', code)
            code = xbmcgui.Dialog().input(words(32000)).strip()
        if code:
            attempt(lambda: link.connect(code), 32001)
