"""Run from a directory containing the pinned switchboard-setup.zip on the Docker host."""

import hashlib
import io
import json
import os
from pathlib import Path
import platform
import re
import subprocess
import sys
import tempfile
from zipfile import ZipFile


def require(ok: bool, message: str) -> None:
    if not ok:
        sys.exit(message)


def run(*args: str) -> str:
    return subprocess.check_output(args, text=True, stdin=subprocess.DEVNULL).strip()


def docker(*args: str) -> str:
    return run('docker', *args)


def inspect_project(project: str, kit: Path) -> tuple[str, str, str, str]:
    name = f'{project}-switchboard-1'
    ids = docker('ps', '-aq', '--no-trunc', '--filter', f'label=com.docker.compose.project={project}')
    fields = ['Id', 'Image', 'State.Running', 'Config.Labels', 'Config.Entrypoint', 'Config.Cmd',
              'Mounts', 'HostConfig.PortBindings', 'NetworkSettings.Networks']
    fmt = '\n'.join('{{json .' + field + '}}' for field in fields)
    cid, image, running, labels, entry, cmd, mounts, ports, networks = map(
        json.loads, docker('container', 'inspect', '--format', fmt, name).splitlines())
    require(running and ids == cid and entry == ['/bin/switchboard'] and cmd == ['serve'] and
            labels.get('com.docker.compose.project') == project and
            labels.get('com.docker.compose.service') == 'switchboard' and
            list(networks) == [project + '_default'], 'Unexpected Compose target')
    volume = project + '_switchboard'
    require(len(mounts) == 1 and mounts[0]['Type'] == 'volume' and mounts[0]['Name'] == volume and
            mounts[0]['Destination'] == '/data' and mounts[0]['RW'] and
            docker('volume', 'inspect', '--format', '{{.Driver}} {{if .Options}}custom{{end}}', volume) == 'local',
            'Unexpected data volume')
    require(list(ports) == ['8787/tcp'] and len(ports['8787/tcp']) == 1, 'Unexpected port mapping')
    binding = ports['8787/tcp'][0]
    ip, port = binding['HostIp'], binding['HostPort']
    require(ip in ('127.0.0.1', '0.0.0.0') and port.isdecimal() and 0 < int(port) <= 65535,
            'Expected a locally reachable published port')
    source = Path(labels.get('com.docker.compose.project.config_files', ''))
    guidance = ('Cannot verify the original Compose files. Check the project.config_files label on the '
                'original Docker host. For a temporary install, recover the verified original release '
                'files at that path only if you can confirm the stock layout. Otherwise stop for review. '
                'Do not delete the volume or overwrite custom files.')
    require(source.is_absolute() and source.name == 'compose.yaml' and ',' not in str(source), guidance)
    try:
        for filename in ('compose.yaml', 'Dockerfile', '.dockerignore'):
            require((source.parent / filename).read_bytes() == (kit / filename).read_bytes(),
                    'Nonstandard Compose files. Preserve the original project and review its overrides.')
    except OSError as error:
        sys.exit(f'{guidance} ({error.strerror})')
    os.environ.update(SWITCHBOARD_BIND=ip, SWITCHBOARD_PORT=port)
    expected = docker('compose', '-p', project, '-f', str(kit / 'compose.yaml'), 'config', '--hash', 'switchboard')
    require(expected == 'switchboard ' + labels['com.docker.compose.config-hash'], 'Custom Compose settings')
    return cid, image, ip, port


def check_health(host: str, port: str) -> None:
    for url in (f'http://127.0.0.1:{port}/health', f'https://{host}/health'):
        code = run('curl', '-q', '--noproxy', '*', '-sS', '--max-time', '8', '-o', '/dev/null',
                   '--retry', '3', '--retry-connrefused', '--retry-delay', '1',
                   '-w', '%{http_code}', '-H', 'Host: ' + host, url)
        require(code == '204', 'Hub health check failed: HTTP ' + code)


def main(version: str, digest: str, project: str, host: str) -> None:
    require(re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+', version) and
            re.fullmatch(r'[a-z0-9][a-z0-9_-]{0,62}', project) and
            re.fullmatch(r'[a-z0-9][a-z0-9.-]+[a-z0-9]', host), 'Invalid version, project or hostname')
    require(not any(k.startswith(('COMPOSE_', 'DOCKER_', 'BUILDX_', 'BUILDKIT_')) or k == 'SWITCHBOARD_CT'
                    for k in os.environ), 'Remove Docker, Compose or guest overrides first')
    archive = Path('switchboard-setup.zip').read_bytes()
    require(hashlib.sha256(archive).hexdigest() == digest, 'Wrong setup ZIP checksum')
    require(docker('context', 'show') == 'default' and
            docker('context', 'inspect', '--format', '{{.Endpoints.docker.Host}}') == 'unix:///var/run/docker.sock',
            'Use the local default Docker engine')
    os.environ['DOCKER_CONTEXT'] = 'default'
    os.umask(0o077)
    recovery = Path(tempfile.mkdtemp(prefix='switchboard-', dir=Path.home()))
    print('Keep the kit and recovery files in', recovery, flush=True)
    with ZipFile(io.BytesIO(archive)) as bundle:
        bundle.extractall(recovery)
    kit = recovery / 'switchboard'
    os.chdir(kit)
    arch = {'x86_64': 'amd64', 'aarch64': 'arm64'}[platform.machine()]
    binary = str(kit / 'dist' / ('linux-' + arch) / 'switchboard')
    # ZipFile does not restore executable bits. Docker may target a different CPU.
    for target in ('linux-amd64', 'linux-arm64'):
        (kit / 'dist' / target / 'switchboard').chmod(0o755)
    require(run(binary, 'version') == version, 'Wrong kit version')
    os.environ.update(SWITCHBOARD_PROJECT=project, COMPOSE_DISABLE_ENV_FILE='1', COMPOSE_REMOVE_ORPHANS='0')
    before = inspect_project(project, kit)
    cid, image, ip, port = before
    check_health(host, port)
    old = docker('exec', cid, 'switchboard', 'version')
    require(tuple(map(int, old.split('.'))) < tuple(map(int, version.split('.'))), 'Not an upgrade')
    saved = recovery / 'previous-image.tar'
    docker('image', 'save', '-o', str(saved), image)
    require(saved.stat().st_size > 0, 'Missing previous image')
    (recovery / 'previous.txt').write_text(f'{old} {image} {project} {ip}:{port}\n')
    backup = docker('exec', cid, 'switchboard', 'backup')
    require(re.fullmatch(r'/data/backups/switchboard-[0-9-]+', backup), 'Unexpected backup path')
    snapshot = recovery / 'backup'
    docker('cp', cid + ':' + backup, str(snapshot))
    for file in (snapshot / 'hub.db', snapshot / 'config.json'):
        require(not file.is_symlink() and file.is_file() and file.stat().st_size > 0, 'Incomplete backup')
    require(inspect_project(project, kit) == before, 'Deployment changed during backup')
    subprocess.run([binary, 'upgrade', str(kit)], check=True, stdin=subprocess.DEVNULL)
    current, _, bind, published = inspect_project(project, kit)
    require((bind, published) == (ip, port), 'Published address changed')
    require(docker('exec', current, 'switchboard', 'version') == version, 'Wrong deployed version')
    check_health(host, port)
    print(f'Switchboard {version}: local and HTTPS health 204')


if __name__ == '__main__':
    require(len(sys.argv) == 5, 'Usage: upgrade-compose.py VERSION KIT_SHA256 PROJECT HUB_HOSTNAME')
    main(*sys.argv[1:])
