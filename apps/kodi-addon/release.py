#!/usr/bin/env python3
"""Makes the downloads of both add-ons, and the lists Kodi finds them in.

Raise the version in service.streamlib/addon.xml first: Kodi only takes a higher one.

    python3 apps/kodi-addon/release.py

To try it with a copy of StreamLib on this machine, and put it back afterwards:

    python3 apps/kodi-addon/release.py --site http://127.0.0.1:3000
"""
import argparse
import hashlib
import shutil
import zipfile
from pathlib import Path
from xml.etree import ElementTree

HERE = Path(__file__).resolve().parent
OUT = HERE.parents[1] / 'public' / 'api' / 'kodi'
SITE = 'https://streamlib.tv'
DECLARATION = '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>\n'


def pack(addon, folder, site):
    """Zips an add-on. Returns the name of the download and its addon.xml."""
    about = (HERE / addon / 'addon.xml').read_text('utf-8').replace(SITE, site)
    version = ElementTree.fromstring(about.encode()).attrib['version']
    name = f'{addon}-{version}.zip'
    folder.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(folder / name, 'w') as archive:
        for file in sorted((HERE / addon).rglob('*')):
            if file.is_dir() or '__pycache__' in file.parts:
                continue
            content = about.encode() if file.name == 'addon.xml' else file.read_bytes()
            # A fixed date, so the same files always make the same download.
            entry = zipfile.ZipInfo(file.relative_to(HERE).as_posix(), (2026, 1, 1, 0, 0, 0))
            archive.writestr(entry, content, zipfile.ZIP_DEFLATED)
    return name, about


ask = argparse.ArgumentParser()
ask.add_argument('--site', default=SITE)
site = ask.parse_args().site

# Only the newest versions stand there.
shutil.rmtree(OUT, ignore_errors=True)
first, _ = pack('repository.streamlib', OUT, site)
name, about = pack('service.streamlib', OUT / 'service.streamlib', site)
shutil.copyfile(HERE / 'service.streamlib' / 'icon.png', OUT / 'service.streamlib' / 'icon.png')

listed = f'{DECLARATION}<addons>\n{about.removeprefix(DECLARATION).strip()}\n</addons>\n'
(OUT / 'addons.xml').write_text(listed, 'utf-8')
(OUT / 'addons.xml.md5').write_text(hashlib.md5(listed.encode()).hexdigest())
# What Kodi shows when someone adds streamlib.tv/kodi/ as a source.
(OUT / 'index.html').write_text(f'<!doctype html>\n<title>StreamLib for Kodi</title>\n<a href="{first}">{first}</a>\n', 'utf-8')
print(f'Made {first} and {name}')
