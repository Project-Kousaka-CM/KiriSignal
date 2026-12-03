"""Refresh notices from the ARM dependency graph. Run after prepare.sh with scripts/arm-env.sh."""
import functools
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
from urllib.parse import quote

ROOT = Path(__file__).resolve().parents[1]
TOOLS = ROOT / '.tools'
SIGNAL = TOOLS / 'signal/pkg/libsignalgo/libsignal'
OUT = ROOT / 'third_party/licenses'
TARGET = 'armv7-unknown-linux-musleabihf'
LEGAL = re.compile(r'^(?:licen[cs]es?|copying|copyright|notice[s]?|patents?|authors|contributors|unlicense|third.party(?:.notices|.licenses)?)(?:$|[.-])', re.I)


def command(*args, cwd):
    return subprocess.check_output(args, cwd=cwd)


def legal_paths(root):
    for directory, folders, files in os.walk(root):
        folders[:] = sorted(f for f in folders if f not in {'.git', 'target', 'node_modules'})
        parent = Path(directory)
        for name in sorted(files):
            path = parent / name
            if LEGAL.match(name) or any(part.lower() in {'licenses', 'licences'} for part in path.relative_to(root).parts[:-1]):
                if path.is_file() and not path.is_symlink() and path.suffix.lower() not in {'.rs', '.c', '.go', '.py'}:
                    yield path


def copy(src, dst):
    dst.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(src, dst)


@functools.cache
def git_tree(repo, revision):
    # Some registry packages omit the workspace's LICENSE when published.
    url = f'https://api.github.com/repos/{repo}/git/trees/{revision}?recursive=1'
    return json.loads(command('curl', '-fLsS', '--retry', '3', url, cwd=ROOT))['tree']


def workspace_licenses(package, crate_dir, destination):
    origin = json.loads((crate_dir / '.cargo_vcs_info.json').read_text())
    revision = origin['git']['sha1']
    repo = package['repository'].removeprefix('https://github.com/').removesuffix('.git')
    ancestors = {Path('.'), *Path(origin.get('path_in_vcs', '')).parents, Path(origin.get('path_in_vcs', ''))}
    copied = []
    for entry in git_tree(repo, revision):
        path = Path(entry['path'])
        if entry['type'] == 'blob' and path.parent in ancestors and LEGAL.match(path.name):
            url = f'https://raw.githubusercontent.com/{repo}/{revision}/{quote(str(path))}'
            dest = destination / 'upstream' / path
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_bytes(command('curl', '-fLsS', '--retry', '3', url, cwd=ROOT))
            copied.append(path)
    if not copied:
        raise RuntimeError(f"No upstream license files for {package['name']} at {revision}")


def collect_rust():
    metadata = json.loads(command('cargo', 'metadata', '--locked', '--format-version', '1',
                                  '--filter-platform', TARGET, cwd=SIGNAL))
    graph = command('cargo', 'tree', '--locked', '-p', 'libsignal-ffi', '--target', TARGET,
                    '-e', 'normal,build', '--prefix', 'none', '--format', '{p}|{l}', cwd=SIGNAL).decode()
    wanted = {re.match(r'(\S+) v([^ |]+)', line).groups() for line in graph.splitlines()}
    selected = [p for p in metadata['packages'] if (p['name'], p['version']) in wanted]
    if len(selected) != len(wanted):
        raise RuntimeError('Ambiguous or incomplete Rust dependency graph')
    records = []
    for p in sorted(selected, key=lambda p: (p['name'], p['version'])):
        folder = Path(p['manifest_path']).parent
        name = p['name'] + '-' + p['version']
        location = OUT / 'rust' / name
        if p['source'] is None:
            location = OUT / 'native/libsignal'
        else:
            paths = list(legal_paths(folder))
            for path in paths:
                copy(path, location / path.relative_to(folder))
            if not any(LEGAL.match(path.name) and path.parent == folder
                       and path.name.lower().startswith(('licen', 'copying', 'unlicense')) for path in paths):
                workspace_licenses(p, folder, location)
        records.append({'name': p['name'], 'version': p['version'], 'license': p['license'],
                        'authors': p['authors'], 'repository': p['repository'],
                        'source': p['source'] or 'libsignal/' + str(folder.relative_to(SIGNAL)),
                        'notices': str(location.relative_to(OUT))})
    (ROOT / 'third_party/rust-components.json').write_text(json.dumps(records, indent=2, ensure_ascii=False) + '\n')
    summary = sorted({line.removesuffix(' (*)').replace(str(SIGNAL), 'libsignal') for line in graph.splitlines()})
    (ROOT / 'third_party/rust-dependencies.txt').write_text('\n'.join(summary) + '\n')


def collect_go():
    engine = ROOT / 'engine'
    listing = command('go', 'list', '-tags', 'netgo osusergo sqlite_omit_load_extension', '-deps',
                      '-f', '{{if .Module}}{{.Module.Path}} {{.Module.Version}} {{.Module.Dir}}{{end}}', '.', cwd=engine)
    for line in sorted(set(listing.decode().splitlines())):
        if not line.strip():
            continue
        name, version, directory = line.split(' ', 2)
        folder = Path(directory)
        if folder in {engine, TOOLS / 'signal'}:
            continue
        dest = OUT / 'go' / (name + '@' + version)
        files = list(legal_paths(folder))
        if not files:
            raise RuntimeError('Missing Go module license: ' + name)
        for path in files:
            copy(path, dest / path.relative_to(folder))
    goroot = Path(command('go', 'env', 'GOROOT', cwd=engine).decode().strip())
    for path in legal_paths(goroot / 'src/vendor'):
        copy(path, OUT / 'native/go-1.27.4' / path.relative_to(goroot))


if __name__ == '__main__':
    if os.environ.get('GOARCH') != 'arm' or os.environ.get('GOOS') != 'linux':
        sys.exit('Source scripts/toolchain.sh and scripts/arm-env.sh first.')
    collect_go()
    collect_rust()
